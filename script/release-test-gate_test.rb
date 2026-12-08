#!/usr/bin/env ruby
require "minitest/autorun"
require "open3"
require "yaml"

class ReleaseTestGate < Minitest::Test
  ROOT = File.expand_path("..", __dir__)
  WORKFLOW = YAML.safe_load(File.read("#{ROOT}/.github/workflows/release.yml"))
  RELEASE = WORKFLOW.fetch("jobs")
  TEST = YAML.safe_load(File.read("#{ROOT}/.github/workflows/test.yml"))
  SNAPSHOT = YAML.safe_load(File.read("#{ROOT}/.github/workflows/release-snapshot.yml"))
  ARTIFACTS = YAML.safe_load(File.read("#{ROOT}/#{RELEASE.fetch('verify-release').fetch('uses')}"))

  def test_named_retries_have_their_own_queue_and_publish_by_tag
    entry = WORKFLOW.fetch("concurrency")
    assert_equal "release-${{ github.ref }}-${{ inputs.tag || 'automatic' }}", entry.fetch("group")
    assert_equal false, entry.fetch("cancel-in-progress")
    publish = RELEASE.fetch("release").fetch("concurrency")
    assert_equal "release-publish-${{ needs.release-please.outputs.tag_name }}", publish.fetch("group")
    assert_equal false, publish.fetch("cancel-in-progress")
  end

  def test_publication_waits_for_success_on_the_resolved_sha
    publish = RELEASE.fetch("release")
    %w[test-tag verify-release].each { |job| assert_includes publish.fetch("needs"), job }
    gates = ["needs.test-tag.result == 'success'", "needs.verify-release.result == 'success'",
             "needs.verify-release.outputs.artifact-id != ''"]
    assert_equal gates.join(" && "), publish.fetch("if")

    tests = RELEASE.fetch("test-tag")
    assert_equal "./.github/workflows/test.yml", tests.fetch("uses")
    sha = "${{ needs.release-please.outputs.sha }}"
    assert_equal sha, tests.fetch("with").fetch("sha")
    assert_equal sha, publish.fetch("env").fetch("RELEASE_SHA")
    assert_equal "${{ needs.release-please.outputs.draft_id }}", publish.fetch("env").fetch("DRAFT_ID")
    release = RELEASE.fetch("verify-release")
    assert_equal sha, release.fetch("with").fetch("sha")
    assert_equal "${{ needs.release-please.outputs.tag_name }}", release.fetch("with").fetch("tag")
    assert_equal "${{ inputs.sha }}", checkout_ref(ARTIFACTS.fetch("jobs").fetch("build"))
    TEST.fetch("jobs").each_value do |job|
      assert_equal "${{ inputs.sha || github.sha }}", checkout_ref(job)
    end
  end

  def test_tag_and_snapshot_build_once_and_propagate_packaging_failure
    build = ARTIFACTS.fetch("jobs").fetch("build")
    steps = build.fetch("steps").select { |step| step.fetch("run", "").include?("goreleaser release") }
    assert_equal 1, steps.size
    step = steps.first
    assert_equal "${{ inputs.tag }}", step.fetch("env").fetch("RELEASE_TAG")
    command = <<~'BASH' + step.fetch("run")
      goreleaser() {
        echo "${GORELEASER_CURRENT_TAG:-snapshot} $*"
        return "$BUILD_STATUS"
      }
    BASH
    {"v1.2.3" => "v1.2.3 release --clean --skip=publish",
     "" => "snapshot release --snapshot --clean --skip=publish"}.each do |tag, expected|
      [0, 13].each do |exit_code|
        env = {"RELEASE_TAG" => tag, "BUILD_STATUS" => exit_code.to_s}
        output, status = Open3.capture2e(env, "/bin/bash", "-e", "-c", command, unsetenv_others: true)
        assert_equal expected, output.strip
        assert_equal exit_code, status.exitstatus
      end
    end
  end

  def test_pr_snapshot_and_tagged_release_share_the_native_matrix
    snapshot = SNAPSHOT.fetch("jobs").fetch("snapshot")
    assert events(SNAPSHOT).key?("pull_request")
    assert_equal RELEASE.fetch("verify-release").fetch("uses"), snapshot.fetch("uses")
    assert_equal({"sha" => "${{ github.sha }}"}, snapshot.fetch("with"))
    verify = ARTIFACTS.fetch("jobs").fetch("verify")
    assert_equal "build", verify.fetch("needs")
    assert_equal "${{ matrix.runner }}", verify.fetch("runs-on")
    platforms = verify.fetch("strategy").fetch("matrix").fetch("include")
    assert_equal({"linux_amd64" => "ubuntu-24.04", "linux_arm64" => "ubuntu-24.04-arm",
                  "darwin_amd64" => "macos-15-intel", "darwin_arm64" => "macos-15"},
                 platforms.map { |p| p.values_at("platform", "runner") }.to_h)
    step = verify.fetch("steps").find { |s| s["run"] }
    assert_equal "${{ matrix.platform }}", step.fetch("env").fetch("PLATFORM")
    assert_equal "${{ inputs.tag }}", step.fetch("env").fetch("RELEASE_TAG")
  end

  def test_verification_and_publication_download_the_same_build_artifact
    build = ARTIFACTS.fetch("jobs").fetch("build")
    upload = action(build, "upload-artifact")
    assert_equal "${{ steps.#{upload.fetch('id')}.outputs.artifact-id }}", build.fetch("outputs").fetch("artifact-id")
    assert_includes upload.fetch("with").fetch("name"), "${{ github.run_attempt }}"
    assert_equal "${{ jobs.build.outputs.artifact-id }}", events(ARTIFACTS).fetch("workflow_call").fetch("outputs").fetch("artifact-id").fetch("value")
    verify = ARTIFACTS.fetch("jobs").fetch("verify")
    matrix_download = action(verify, "download-artifact").fetch("with")
    assert_equal "${{ needs.build.outputs.artifact-id }}", matrix_download.fetch("artifact-ids")
    assert_equal "error", matrix_download.fetch("digest-mismatch")
    publish = RELEASE.fetch("release")
    publish_download = action(publish, "download-artifact").fetch("with")
    assert_equal "${{ needs.verify-release.outputs.artifact-id }}", publish_download.fetch("artifact-ids")
    assert_equal "error", publish_download.fetch("digest-mismatch")
  end

  def test_release_pr_dispatches_test_at_its_head
    assert events(TEST).key?("workflow_dispatch")
    job = RELEASE.fetch("test-release-pr")
    assert_equal "write", job.fetch("permissions").fetch("actions")
    dispatch = job.fetch("steps").first
    assert_equal "${{ needs.release-please.outputs.pr_branch }}", dispatch.fetch("env").fetch("PR_BRANCH")
    commands = <<~'BASH' + dispatch.fetch("run")
      gh() {
        [[ "$*" == "workflow run test.yml --repo fixture/tnnl --ref release-pr" ]]
      }
    BASH
    _, status = Open3.capture2e({"GITHUB_REPOSITORY" => "fixture/tnnl", "PR_BRANCH" => "release-pr"},
                                "/bin/bash", "-eu", "-c", commands, unsetenv_others: true)
    assert status.success?
  end

  private

  def events(workflow)
    workflow.fetch("on") { workflow.fetch(true) } # YAML 1.1 reads "on" as true.
  end

  def action(job, name)
    job.fetch("steps").find { |step| step["uses"].to_s.start_with?("actions/#{name}@") }
  end

  def checkout_ref(job)
    action(job, "checkout").fetch("with").fetch("ref")
  end
end
