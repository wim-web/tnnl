package target

import "fmt"

// Resolved is a fully validated ECS target ready for Session Manager.
type Resolved struct {
	ECSCluster    string
	ClusterName   string
	TaskARN       string
	TaskID        string
	ContainerName string
	RuntimeID     string
}

// SSMTarget returns the Session Manager target for the runtime ID observed during selection.
func (r Resolved) SSMTarget() string {
	return FormatSSMTarget(r.ClusterName, r.TaskID, r.RuntimeID)
}

// FormatSSMTarget returns the Session Manager target for an ECS container.
func FormatSSMTarget(clusterName, taskID, runtimeID string) string {
	return fmt.Sprintf("ecs:%s_%s_%s", clusterName, taskID, runtimeID)
}
