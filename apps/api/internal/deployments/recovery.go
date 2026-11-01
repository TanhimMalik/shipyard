package deployments

import (
	"errors"
	"time"
)

var (
	ErrNoRecovery         = errors.New("no unfinished recovery")
	ErrRecoveryNotFound   = errors.New("recovery not found")
	ErrManagedAppNotFound = errors.New("managed app not found")
)

const (
	RecoveryStarting       = "STARTING"
	RecoveryHealthChecking = "HEALTH_CHECKING"
	RecoveryActivating     = "ACTIVATING"
	RecoveryFailed         = "FAILED"
	RecoveryComplete       = "COMPLETE"
)

type DesiredApp struct {
	ProjectID     string     `json:"project_id"`
	DeploymentID  string     `json:"deployment_id"`
	Running       bool       `json:"running"`
	InstanceCount int        `json:"instance_count"`
	Generation    int64      `json:"generation"`
	RetryAfter    *time.Time `json:"retry_after"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ManagedApp separates the desired release, current route, and latest container
// observation from the immutable deployment attempt history.
type ManagedApp struct {
	Desired    DesiredApp      `json:"desired"`
	Deployment Deployment      `json:"deployment"`
	Active     RouteBinding    `json:"active"`
	Instance   RuntimeInstance `json:"instance"`
}

type Recovery struct {
	ID                  string        `json:"id"`
	ProjectID           string        `json:"project_id"`
	DeploymentID        string        `json:"deployment_id"`
	InstanceID          string        `json:"instance_id"`
	Generation          int64         `json:"generation"`
	Status              string        `json:"status"`
	Token               string        `json:"-"`
	Previous            RouteBinding  `json:"previous"`
	Target              *RouteBinding `json:"target"`
	ReadinessPassed     *bool         `json:"readiness_passed"`
	ReadinessAttempts   *int          `json:"readiness_attempts"`
	ReadinessStatusCode *int          `json:"readiness_status_code"`
	ReadinessCheckedAt  *time.Time    `json:"readiness_checked_at"`
	FailureReason       *string       `json:"failure_reason"`
	CreatedAt           time.Time     `json:"created_at"`
	UpdatedAt           time.Time     `json:"updated_at"`
	FinishedAt          *time.Time    `json:"finished_at"`
}

type Retirement struct {
	Deployment Deployment
	Instance   RuntimeInstance
	Active     RouteBinding
	Generation int64
}
