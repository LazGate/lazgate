// Package storageerrors defines persistence failures independently of a database backend.
package storageerrors

import "errors"

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("configuration changed concurrently")
var ErrDuplicateConnection = errors.New("connection already exists for user, node and name")
