package api

import "github.com/Mandalorian007/homelab-ci/cli/internal/api/gen"

// The wire types are the ones oapi-codegen generates from
// openapi/openapi.json, re-exported here under their spec names so callers
// don't import ./gen. Aliases (not new types) mean a spec change that
// renames or retypes a field breaks the build instead of drifting silently.
type (
	// Users.
	Me           = gen.Me
	User         = gen.Me_User
	Installation = gen.Installation

	// Services and deploys.
	Service       = gen.Service
	ServiceDetail = gen.ServiceDetail
	ServiceState  = gen.ServiceState
	Deploy        = gen.Deploy
	DeployStep    = gen.DeployStep
	DeployStatus  = gen.DeployStatus
	DeployTrigger = gen.DeployTrigger
	DeviceRef     = gen.DeviceRef
	StepStatus    = gen.StepStatus
	DeployLogs    = gen.DeployLogs
	DeployLogLine = gen.DeployLogLine
	LogStream     = gen.LogStream

	// HomelabConfig is the parsed .homelab.yml the server stored for a deploy.
	HomelabConfig = gen.HomelabConfig
	EnvSource     = gen.EnvSource
	Template      = gen.Template

	RollbackRequest = gen.RollbackRequest

	// Devices.
	Device              = gen.Device
	CreateDeviceRequest = gen.CreateDeviceRequest
	CreatedDevice       = gen.CreatedDevice

	// Agents.
	HeartbeatRequest   = gen.HeartbeatRequest
	HeartbeatResponse  = gen.HeartbeatResponse
	AgentJob           = gen.AgentJob
	AppendLogsRequest  = gen.AppendLogsRequest
	AgentLogLine       = gen.AppendLogsRequest_Lines
	AppendLogsResponse = gen.AppendLogsResponse
	UpdateJobRequest   = gen.UpdateJobRequest
	JobStatus          = gen.UpdateJobRequestStatus
	UpdateJobResponse  = gen.UpdateJobResponse
)

// Deploy statuses (DeployStatus).
const (
	StatusQueued     = gen.DeployStatusQueued
	StatusRunning    = gen.DeployStatusRunning
	StatusSucceeded  = gen.DeployStatusSucceeded
	StatusFailed     = gen.DeployStatusFailed
	StatusRolledBack = gen.DeployStatusRolledBack
	StatusCancelled  = gen.DeployStatusCancelled
)

// Statuses an agent may report (UpdateJobRequest.status: DeployStatus minus queued).
const (
	JobRunning    = gen.UpdateJobRequestStatusRunning
	JobSucceeded  = gen.UpdateJobRequestStatusSucceeded
	JobFailed     = gen.UpdateJobRequestStatusFailed
	JobRolledBack = gen.UpdateJobRequestStatusRolledBack
	JobCancelled  = gen.UpdateJobRequestStatusCancelled
)

// Step statuses (StepStatus).
const (
	StepPending   = gen.StepStatusPending
	StepRunning   = gen.StepStatusRunning
	StepSucceeded = gen.StepStatusSucceeded
	StepFailed    = gen.StepStatusFailed
	StepSkipped   = gen.StepStatusSkipped
)

// Log streams (LogStream).
const (
	StreamStdout = gen.Stdout
	StreamStderr = gen.Stderr
	StreamSystem = gen.System
)

// Templates (Template). The API enum is docker-only in milestone 1.
// TemplateNative is not in the spec yet (it arrives in M2); the agent keeps
// it so a stray native job hits the placeholder executor and fails clearly.
const (
	TemplateDocker          = gen.Docker
	TemplateNative Template = "native"
)

// Service states (ServiceState).
const (
	StateHealthy       = gen.ServiceStateHealthy
	StateDeploying     = gen.ServiceStateDeploying
	StateFailed        = gen.ServiceStateFailed
	StateRolledBack    = gen.ServiceStateRolledBack
	StateCancelled     = gen.ServiceStateCancelled
	StateNeverDeployed = gen.ServiceStateNeverDeployed
)

// EnvProviderInfisical is the only EnvSource provider.
const EnvProviderInfisical = gen.Infisical
