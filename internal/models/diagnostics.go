package models

// ErrorSource identifies the fault domain responsible for a failure.
type ErrorSource string

const (
	ErrorSourceHub     ErrorSource = "hub"
	ErrorSourceRclone  ErrorSource = "rclone"
	ErrorSourceRemote  ErrorSource = "remote"
	ErrorSourceLocalOS ErrorSource = "local_os"
	ErrorSourceUnknown ErrorSource = "unknown"
)

// ErrorAttribution carries structured diagnostic attribution and upstream correlation metadata.
type ErrorAttribution struct {
	CorrelationID string      `json:"correlation_id,omitempty"`
	Source        ErrorSource `json:"source"`
	Component     string      `json:"component,omitempty"`
	ErrorType     string      `json:"error_type,omitempty"`
	ErrorRaw      string      `json:"error_raw,omitempty"`
	RCJobID       int         `json:"rc_job_id,omitempty"`
	RCExecuteID   string      `json:"rc_execute_id,omitempty"`
	RcloneVersion string      `json:"rclone_version,omitempty"`
	Endpoint      string      `json:"endpoint,omitempty"`
	HTTPStatus    int         `json:"http_status,omitempty"`
}
