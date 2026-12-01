#!/usr/bin/env ruby
require "minitest/autorun"
require "open3"
require "yaml"

class ReleaseTestGate < Minitest::Test
  ROOT = File.expand_path("..", __dir__)
  RELEASE = YAML.safe_load(File.read("#{ROOT}/.github/workflows/release.yml")).fetch("jobs")
  TEST = YAML.safe_load(File.read("#{ROOT}/.github/workflows/test.yml"))

  def test_publication_waits_for_success_on_the_resolved_sha
    publish = RELEASE.fetch("release")
    assert_includes publish.fetch("needs"), "test-tag"
    assert_equal "needs.test-tag.result == 'success'", publish.fetch("if")

    tests = RELEASE.fetch("test-tag")
    assert_equal "./.github/workflows/test.yml", tests.fetch("uses")
    sha = "${{ needs.release-please.outputs.sha }}"
    assert_equal sha, tests.fetch("with").fetch("sha")
    assert_equal sha, publish.fetch("env").fetch("RELEASE_SHA")
    assert_equal "${{ env.RELEASE_SHA }}", checkout_ref(publish)
    TEST.fetch("jobs").each_value do |job|
      assert_equal "${{ inputs.sha || github.sha }}", checkout_ref(job)
    end
  end

  def test_release_pr_dispatches_test_at_its_head
    events = TEST.fetch("on") { TEST.fetch(true) } # YAML 1.1 reads "on" as true.
    assert events.key?("workflow_dispatch")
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

  def checkout_ref(job)
    checkout = job.fetch("steps").find { |step| step["uses"].to_s.start_with?("actions/checkout@") }
    checkout.fetch("with").fetch("ref")
  end
end
