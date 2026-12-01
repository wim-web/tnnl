package terraform_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestDemoTaskPolicyAllowsOnlySessionChannels(t *testing.T) {
	file, err := os.Open("ecs-exec-channels.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	var policy struct {
		Version   string
		Statement []struct {
			Sid      string
			Effect   string
			Action   []string
			Resource string
		}
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		t.Fatal(err)
	}

	var allowed []string
	for _, statement := range policy.Statement {
		if statement.Effect != "Allow" || statement.Resource != "*" {
			t.Fatalf("expected an Allow on *, got %+v", statement)
		}
		allowed = append(allowed, statement.Action...)
	}
	slices.Sort(allowed)
	allowed = slices.Compact(allowed)
	want := []string{
		"ssmmessages:CreateControlChannel",
		"ssmmessages:CreateDataChannel",
		"ssmmessages:OpenControlChannel",
		"ssmmessages:OpenDataChannel",
	}
	if !slices.Equal(allowed, want) {
		t.Errorf("allowed actions = %v, want %v", allowed, want)
	}
}
