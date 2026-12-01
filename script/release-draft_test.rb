require "fileutils"
require "json"
require "minitest/autorun"
require "open3"
require "tmpdir"
require "yaml"

class ReleaseDraftTest < Minitest::Test
  ROOT = File.expand_path("..", __dir__)
  WORKFLOW = YAML.load_file("#{ROOT}/.github/workflows/release.yml")
  PREPARE = WORKFLOW.fetch("jobs").fetch("release-please").fetch("steps")
  ACTION = PREPARE.find { |s| s["id"] == "release" }
  SELECT = PREPARE.find { |s| s["id"] == "draft" }
  PUBLISH = WORKFLOW.fetch("jobs").fetch("release").fetch("steps").find { |s| s["run"] }
  SHA = "a" * 40
  MOVED = "b" * 40
  TAG = "v1.2.3"
  OLD = "v1.2.2"
  FILES = %w[tnnl_darwin_amd64.tar.gz tnnl_darwin_arm64.tar.gz
             tnnl_linux_amd64.tar.gz tnnl_linux_arm64.tar.gz checksums.txt]

  # The release API is keyed by draft ID. Each response page holds two assets.
  # Hash the remote bytes independently of the workflow's checksum command.
  COMMANDS = <<~'BASH'
    gh() {
      local release="$FIXTURE/release.json"
      local endpoint="repos/$GITHUB_REPOSITORY/releases/$(jq -r .id "$release")"
      local tag
      tag=$(jq -r .tag_name "$release")
      case "$1 $2" in
        'release view')
          [[ "$3" == "$tag" && "$4" == --json ]] || return 1
          jq --arg fields "$5" '
            {databaseId: .id, isDraft: .draft, tagName: .tag_name, targetCommitish: .target_commitish}
            | with_entries(select(.key | IN($fields | split(",")[])))' "$release"
          ;;
        "api repos/$GITHUB_REPOSITORY/commits/tags/$tag")
          [[ "$3 $4" == "--jq .sha" ]] || return 1
          cat "$FIXTURE/tag-sha"
          ;;
        "api $endpoint") cat "$release" ;;
        'api --paginate')
          [[ "$3" == --slurp && "$4" == "$endpoint/assets?per_page=100" ]] || return 1
          ruby -rjson -rdigest -e '
            Dir.chdir(ARGV.first)
            assets = Dir.children(".").sort.map do |name|
              digest = "sha256:" + Digest::SHA256.file(name).hexdigest
              {id: File.stat(name).ino, name: name, digest: ENV["NO_DIGEST"] == name ? nil : digest}
            end
            puts assets.each_slice(2).to_a.to_json
          ' "$FIXTURE/assets"
          ;;
        'api --method')
          if [[ "$3" == DELETE ]]; then
            [[ "$4" =~ ^repos/$GITHUB_REPOSITORY/releases/assets/([0-9]+)$ ]] || return 1
            local id="${BASH_REMATCH[1]}"
            jq -e '.draft == true' "$release" >/dev/null || return 1
            ruby -e 'Dir.chdir(ARGV[0]); name = Dir.children(".").find { |n| File.stat(n).ino == Integer(ARGV[1]) }; File.unlink(name)' "$FIXTURE/assets" "$id"
            return
          fi
          [[ "$3" == PATCH && "$4" == "$endpoint" && " $* " == *" -F draft=false "* ]] || return 1
          [[ " $* " == *" -f make_latest=legacy "* ]] || { echo "lost version ordering"; return 1; }
          [[ "$FAIL_AT" != publish ]] || { echo "fixture publish failure"; return 1; }
          jq '.draft = false' "$release" > "$release.tmp" && mv "$release.tmp" "$release"
          local latest
          latest=$(cat "$FIXTURE/latest")
          printf '%s\n' "$tag" "$latest" | sort -V | tail -1 > "$FIXTURE/latest"
          ;;
        *) echo "Unexpected gh command: $*" >&2; return 1 ;;
      esac
    }

    curl() {
      local url="${!#}" file="" name template
      while (( $# )); do
        if [[ "$1" == --data-binary ]]; then file=${2#@}; shift; fi
        shift
      done
      name=${file##*/}
      template=$(jq -r .upload_url "$FIXTURE/release.json")
      [[ "$url" == "${template%%\{*}?name=$name" && -f "$file" ]] || return 1
      [[ ! -e "$FIXTURE/assets/$name" ]] || { echo "Duplicate upload: $name"; return 1; }
      cp "$file" "$FIXTURE/assets/$name"
      echo "$name" >> "$FIXTURE/uploads"
      if [[ -f "$FIXTURE/after-upload" ]]; then (cd "$FIXTURE" && bash after-upload); fi
      [[ "$FAIL_AT" != upload ]] || { echo "fixture upload failure"; return 1; }
    }
  BASH

  def setup
    @dir = Dir.mktmpdir("tnnl-release-draft-")
    FileUtils.mkdir_p(["#{@dir}/dist", "#{@dir}/assets"])
    config = JSON.parse(File.read("#{ROOT}/#{ACTION.fetch('with').fetch('config-file')}"))
    package = config.merge(config.fetch("packages").fetch("."))
    write("release.json", {id: 26, tag_name: TAG, target_commitish: SHA, draft: package.fetch("draft"),
                            upload_url: "https://uploads.example.test/releases/26/assets{?name,label}"}.to_json)
    write("tag-sha", SHA) if !package["draft"] || package["force-tag-creation"]
    write("latest", package["draft"] ? OLD : TAG)
    write("uploads", "")
    FILES.each { |name| write("dist/#{name}", "#{TAG} #{name}\n") }
  end

  def teardown
    FileUtils.remove_entry(@dir)
  end

  def test_selects_the_original_draft_for_automatic_and_named_runs
    events = WORKFLOW["on"] || WORKFLOW.fetch(true)
    assert events.fetch("workflow_dispatch").fetch("inputs").key?("tag")
    assert_equal "inputs.tag == ''", ACTION.fetch("if")
    assert_empty select_draft("", "").last
    [["", TAG, SHA], ["", TAG, ""], [TAG, "", ""]].each do |requested, created, action_sha|
      error, outputs = select_draft(requested, created, action_sha)
      assert_nil error
      assert_equal({"tag_name" => TAG, "sha" => SHA, "draft_id" => "26"}, outputs)
    end
  end

  def test_rejects_tag_already_moved_at_selection
    write("tag-sha", MOVED)
    [[TAG, "", ""], ["", TAG, SHA]].each do |args|
      error, outputs = select_draft(*args)
      assert_includes error, "#{TAG} points to #{MOVED}, but the draft targets #{SHA}"
      assert_empty outputs
    end
  end

  def test_rejects_conflicting_action_sha_and_historical_branch_targets
    error, outputs = select_draft("", TAG, MOVED)
    assert_includes error, "Release Please returned #{MOVED}"
    assert_empty outputs
    ["main", nil].each do |target|
      edit_release("target_commitish" => target)
      error, outputs = select_draft(TAG, "")
      assert_includes error, "no original commit SHA"
      assert_empty outputs
    end
  end

  def test_resumes_partial_uploads_and_preserves_published_assets
    assert_includes publish("FAIL_AT" => "upload"), "fixture upload failure"
    assert_equal 1, remote_files.size
    assert_still_draft
    assert_includes publish("FAIL_AT" => "publish"), "fixture publish failure"
    assert_equal FILES.sort, remote_files
    assert_still_draft
    assert_nil publish
    assert_equal FILES.sort, read("uploads").lines.map(&:chomp).sort
    assert_equal TAG, read("latest").strip
    assert_equal false, release.fetch("draft")
    FILES.each { |name| assert_equal read("dist/#{name}"), read("assets/#{name}") }
    error, outputs = select_draft(TAG, "")
    assert_nil error
    assert_empty outputs
    write("dist/checksums.txt", "replacement")
    assert_includes publish, "no longer the selected draft"
    refute_equal "replacement", read("assets/checksums.txt")
  end

  def test_older_retry_preserves_a_newer_latest_release
    write("latest", "v1.2.4")
    assert_nil publish
    assert_equal false, release.fetch("draft")
    assert_equal "v1.2.4", read("latest").strip
  end

  def test_extra_asset_blocks_all_changes
    write("assets/obsolete.tar.gz", "extra")
    write("assets/checksums.txt", "previous build")
    assert_includes publish, "Unexpected draft assets"
    assert_equal "extra", read("assets/obsolete.tar.gz")
    assert_equal "previous build", read("assets/checksums.txt")
    assert_empty read("uploads")
    assert_still_draft
  end

  def test_fresh_build_replaces_only_outdated_files_of_the_selected_draft
    archive = "tnnl_linux_arm64.tar.gz"
    FILES.each { |name| write("assets/#{name}", read("dist/#{name}")) }
    write("dist/#{archive}", "rebuilt at a later time")
    write("dist/checksums.txt", "checksums of the new build")
    assert_nil publish
    assert_equal [archive, "checksums.txt"].sort, read("uploads").lines.map(&:chomp).sort
    FILES.each { |name| assert_equal read("dist/#{name}"), read("assets/#{name}") }
    assert_equal false, release.fetch("draft")
  end

  def test_missing_remote_digest_prevents_publication
    write("assets/checksums.txt", read("dist/checksums.txt"))
    assert_includes publish("NO_DIGEST" => "checksums.txt"), "differ from the five verified files"
    assert_still_draft
  end

  def test_missing_local_file_prevents_upload
    File.unlink("#{@dir}/dist/tnnl_linux_arm64.tar.gz")
    refute_nil publish
    assert_empty remote_files
    assert_still_draft
  end

  def test_rechecks_all_remote_assets_after_upload
    ["echo extra > assets/obsolete.tar.gz", "echo stale > assets/checksums.txt",
     "rm assets/tnnl_linux_arm64.tar.gz"].each do |change|
      leave_one_upload(change)
      assert_includes publish, "differ from the five verified files"
      assert_still_draft
    end
  end

  def test_rechecks_the_tag_and_the_selected_draft_after_upload
    leave_one_upload("echo #{MOVED} > tag-sha")
    assert_includes publish, "now points to #{MOVED}"
    assert_still_draft
    write("tag-sha", SHA)
    leave_one_upload("jq '.target_commitish = \"main\"' release.json > new.json && mv new.json release.json")
    assert_includes publish, "no longer the selected draft"
    assert_still_draft
    edit_release("target_commitish" => SHA)
    leave_one_upload("jq '.id = 27' release.json > new.json && mv new.json release.json")
    refute_nil publish
    assert_equal 27, release.fetch("id")
    assert_still_draft
  end

  private

  def run_step(step, env)
    vars = {"PATH" => ENV.fetch("PATH"), "FIXTURE" => @dir, "GITHUB_REPOSITORY" => "fixture/tnnl",
            "GH_TOKEN" => "fixture", "FAIL_AT" => ""}.merge(env)
    dir = File.join(@dir, step.fetch("working-directory", "."))
    output, status = Open3.capture2e(vars, "/bin/bash", "-eo", "pipefail", "-c", COMMANDS + step.fetch("run"),
                                     chdir: dir, unsetenv_others: true)
    status.success? ? nil : output
  end

  def select_draft(requested, created, action_sha = "")
    values = {"${{ inputs.tag }}" => requested, "${{ steps.release.outputs.tag_name }}" => created,
              "${{ steps.release.outputs.sha }}" => action_sha}
    env = SELECT.fetch("env").transform_values { |v| values.fetch(v, "") }
    write("output", "")
    error = run_step(SELECT, env.merge("GITHUB_OUTPUT" => "#{@dir}/output"))
    [error, read("output").lines.map { |line| line.chomp.split("=", 2) }.to_h]
  end

  def publish(env = {})
    run_step(PUBLISH, {"RELEASE_TAG" => TAG, "RELEASE_SHA" => SHA, "DRAFT_ID" => "26"}.merge(env))
  end

  def leave_one_upload(change)
    FileUtils.rm_f(Dir["#{@dir}/assets/*"])
    (FILES - ["checksums.txt"]).each { |name| write("assets/#{name}", read("dist/#{name}")) }
    write("after-upload", change)
  end

  def assert_still_draft
    assert_equal true, release.fetch("draft")
    assert_equal OLD, read("latest").strip
  end

  def release
    JSON.parse(read("release.json"))
  end

  def edit_release(fields)
    write("release.json", release.merge(fields).to_json)
  end

  def remote_files
    Dir.children("#{@dir}/assets").sort
  end

  def read(path)
    File.read(File.join(@dir, path))
  end

  def write(path, contents)
    File.write(File.join(@dir, path), contents)
  end
end
