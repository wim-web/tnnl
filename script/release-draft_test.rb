require "fileutils"
require "json"
require "open3"
require "tmpdir"
require "yaml"

root = File.expand_path("..", __dir__)
workflow = YAML.load_file(File.join(root, ".github/workflows/release.yml"))
triggers = workflow["on"] || workflow.fetch(true) # Psych also reads "on" as a YAML 1.1 boolean.
triggers.fetch("workflow_dispatch").fetch("inputs").fetch("tag")
jobs = workflow.fetch("jobs")
prepare = jobs.fetch("release-please").fetch("steps")
action = prepare.find { |step| step["uses"].to_s.start_with?("googleapis/release-please-action@") }
selector = prepare.find { |step| step["id"] == "draft" }
config = JSON.parse(File.read(File.join(root, action.fetch("with").fetch("config-file"))))
package = config.merge(config.fetch("packages").fetch("."))
distribute = jobs.fetch("release").fetch("steps").drop_while do |step|
  !step.fetch("run", "").include?("goreleaser release")
end

# The workflow's shell steps run against files representing the tag, draft and
# public latest release. A failed upload can leave an asset on the draft.
COMMANDS = <<~'BASH'
  goreleaser() {
    if [[ "$FAIL_AT" == build ]]; then echo "fixture build failure"; return 1; fi
    if [[ ! -f "tags/$RELEASE_TAG" ]]; then echo "Missing Git tag $RELEASE_TAG"; return 1; fi
    [[ " $* " == *" --skip=publish "* ]] || return 1
    rm -rf dist
    cp -R build dist
  }

  gh() {
    local tag file dest endpoint
    case "$1 $2" in
      api\ repos/"$GITHUB_REPOSITORY"/commits/tags/*)
        tag=${2##*/}
        cat "tags/$tag"
        ;;
      'release view')
        tag=$3
        [[ -d "releases/$tag" ]] || return 1
        jq -n --argjson draft "$(cat "releases/$tag/draft")" \
          '{isDraft: $draft, databaseId: 26}' | jq -r "${!#}"
        ;;
      'release upload')
        tag=$3
        shift 3
        for file in "$@"; do
          [[ "$file" != --clobber ]] || continue
          dest="releases/$tag/assets/${file##*/}"
          if [[ -e "$dest" && " $* " != *" --clobber "* ]]; then
            echo "Asset already exists: $dest"
            return 1
          fi
          cp "$file" "$dest" || return 1
          if [[ "$FAIL_AT" == upload ]]; then echo "fixture upload failure"; return 1; fi
        done
        ;;
      'api --method')
        endpoint="repos/$GITHUB_REPOSITORY/releases/26"
        [[ "$3" == PATCH && "$4" == "$endpoint" && " $* " == *" -F draft=false "* ]] || return 1
        if [[ "$FAIL_AT" == publish ]]; then echo "fixture publish failure"; return 1; fi
        echo false >"releases/$RELEASE_TAG/draft"
        echo "$RELEASE_TAG" >latest
        ;;
      *)
        echo "Unexpected gh command: $*" >&2
        return 1
        ;;
    esac
  }
BASH

def run_steps(steps, env)
  env = {"PATH" => ENV.fetch("PATH"), "GITHUB_REPOSITORY" => "fixture/tnnl", "FAIL_AT" => ""}.merge(env)
  steps.each do |step|
    next unless step["run"]
    output, status = Open3.capture2e(env, "bash", "-eo", "pipefail", "-c",
                                     COMMANDS + step["run"], unsetenv_others: true)
    return "#{step.fetch('name')} failed: #{output}" unless status.success?
  end
  nil
end

old = "v1.2.2"
tag = "v1.2.3"
sha = "a" * 40
assets = %w[tnnl_darwin_amd64.tar.gz tnnl_darwin_arm64.tar.gz
            tnnl_linux_amd64.tar.gz tnnl_linux_arm64.tar.gz checksums.txt]

Dir.mktmpdir("tnnl-release-draft-") do |dir|
  Dir.chdir(dir) do
    FileUtils.mkdir_p(["tags", "releases/#{tag}/assets", "releases/#{old}/assets", "script", "build"])
    assets.each do |name|
      File.write("releases/#{old}/assets/#{name}", old)
      File.write("build/#{name}", "#{tag} #{name}")
    end
    File.write("releases/#{old}/draft", "false")
    # GitHub defers a draft's tag until publication unless Release Please creates it.
    File.write("tags/#{tag}", sha) if !package["draft"] || package["force-tag-creation"]
    File.write("releases/#{tag}/draft", package.fetch("draft", false).to_s)
    File.write("latest", package["draft"] ? old : tag)
    raise "#{tag} became latest before upload" unless File.read("latest").strip == old
    File.write("script/verify-release-artifacts.sh", <<~'BASH')
      if [[ "$FAIL_AT" == verify ]]; then echo "fixture verify failure"; exit 1; fi
      [[ -s dist/checksums.txt ]]
    BASH

    # A manual dispatch has no newly created release output from Release Please.
    select_tag = lambda do |requested, created|
      values = {"${{ inputs.tag }}" => requested, "${{ steps.release.outputs.tag_name }}" => created}
      env = selector.fetch("env").transform_values { |value| values.fetch(value, "") }
      File.write("output", "")
      error = run_steps([selector], env.merge("GITHUB_OUTPUT" => File.expand_path("output")))
      raise error if error
      outputs = File.readlines("output", chomp: true).map { |line| line.split("=", 2) }.to_h
      if outputs.key?("tag_name")
        raise "selected untested SHA" unless outputs.fetch("sha") == sha
      end
      outputs.fetch("tag_name", "")
    end

    raise "tag dispatch would rerun Release Please" unless action["if"] == "inputs.tag == ''"
    raise "selected a tag on an ordinary push" unless select_tag.call("", "").empty?
    selected = select_tag.call("", tag)
    {"build" => 0, "verify" => 0, "upload" => 1, "publish" => assets.size}.each do |failure, count|
      raise "expected draft #{tag}, got #{selected.inspect}" unless selected == tag
      error = run_steps(distribute, "RELEASE_TAG" => selected, "RELEASE_SHA" => sha, "FAIL_AT" => failure)
      raise "expected #{failure} failure, got #{error.inspect}" unless error.to_s.include?("fixture #{failure} failure")
      raise "#{File.read('latest').strip} became latest after #{failure} failed" unless File.read("latest").strip == old
      raise "draft was published" unless File.read("releases/#{tag}/draft").strip == "true"
      uploaded = Dir.children("releases/#{tag}/assets")
      raise "unexpected assets after #{failure} failure: #{uploaded}" unless uploaded.size == count
      File.write("releases/#{tag}/assets/#{uploaded.first}", "partial upload") if failure == "upload"
      selected = select_tag.call(tag, "")
    end

    missing = "tnnl_linux_arm64.tar.gz"
    File.rename("build/#{missing}", missing)
    error = run_steps(distribute, "RELEASE_TAG" => selected, "RELEASE_SHA" => sha)
    raise "published without #{missing}" unless error && File.read("latest").strip == old
    File.rename(missing, "build/#{missing}")

    File.write("tags/#{tag}", "b" * 40)
    error = run_steps(distribute, "RELEASE_TAG" => selected, "RELEASE_SHA" => sha)
    raise "published a moved tag" unless error.to_s.include?("now points to") && File.read("latest").strip == old
    File.write("tags/#{tag}", sha)
    error = run_steps(distribute, "RELEASE_TAG" => selected, "RELEASE_SHA" => sha)
    raise error if error
    raise "retry did not publish #{tag}" unless File.read("latest").strip == tag && File.read("releases/#{tag}/draft").strip == "false"
    assets.each do |name|
      raise "wrong published asset #{name}" unless File.read("releases/#{tag}/assets/#{name}") == File.read("build/#{name}")
    end

    raise "selected a published release for retry" unless select_tag.call(tag, "").empty?
    File.write("build/checksums.txt", "replacement")
    error = run_steps(distribute, "RELEASE_TAG" => tag)
    raise "expected to reject the published release, got #{error.inspect}" unless error.to_s.include?("already published")
    raise "overwrote a published asset" if File.read("releases/#{tag}/assets/checksums.txt") == "replacement"
  end
end

puts "#{old} stayed latest through build, verification, upload and publication failures."
puts "Retrying #{tag} published all five files. A later retry preserved its published assets."
