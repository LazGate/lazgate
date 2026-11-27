package model

type Status string

const (
	StatusMaintenance Status = "maintenance"
	StatusResuming    Status = "resuming"
	StatusActive      Status = "active"
	StatusAbsent      Status = "absent"
	StatusHeld        Status = "held"
	StatusDeleted     Status = "deleted"
	StatusError       Status = "error"
)
