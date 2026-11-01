package deployments

import (
	"context"
	"encoding/json"
	"time"
)

type Event struct {
	ID           string          `json:"id"`
	DeploymentID string          `json:"deployment_id"`
	Kind         string          `json:"kind"`
	Message      string          `json:"message"`
	Metadata     json.RawMessage `json:"metadata"`
	CreatedAt    time.Time       `json:"created_at"`
}

type ProjectStatus struct {
	Active    *RouteBinding     `json:"active"`
	Desired   *DesiredApp       `json:"desired"`
	Instances []RuntimeInstance `json:"instances"`
	Recovery  *Recovery         `json:"recovery"`
}

type RecentDeployment struct {
	ProjectName string     `json:"project_name"`
	Deployment  Deployment `json:"deployment"`
}

type Overview struct {
	ProjectCount         int64              `json:"project_count"`
	ObservedRunningCount int64              `json:"observed_running_count"`
	UnfinishedCount      int64              `json:"unfinished_count"`
	AttentionCount       int64              `json:"attention_count"`
	RecentDeployments    []RecentDeployment `json:"recent_deployments"`
}

type ActivityStore interface {
	ListEvents(ctx context.Context, deploymentID string, after int64, limit int) ([]Event, error)
	ProjectStatus(context.Context, string) (ProjectStatus, error)
	Overview(context.Context) (Overview, error)
}
