package amnezia

// InstallFailureCode is a public, non-sensitive provisioning failure category.
type InstallFailureCode string

// InstallError crosses the scenario/queue boundary without exposing native output.
type InstallError struct {
	Code   InstallFailureCode
	detail string
}

func (e *InstallError) Error() string { return string(e.Code) + ": " + e.detail }
