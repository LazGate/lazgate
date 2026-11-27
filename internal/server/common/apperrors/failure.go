package apperrors

// Failure describes a public application failure without binding it to a transport.
type FailureKind string

const (
	Invalid         FailureKind = "invalid"
	Unauthenticated FailureKind = "unauthenticated"
	Forbidden       FailureKind = "forbidden"
	NotFound        FailureKind = "not_found"
	Conflict        FailureKind = "conflict"
	Internal        FailureKind = "internal"
)

type Failure struct {
	Kind    FailureKind
	Message string
}

func (e Failure) Error() string { return e.Message }
