package admin

import (
	"context"
	"testing"
)

func TestNamesAreValidatedBeforeUserCreation(t *testing.T) {
	svc := NewUsers(nil, nil)
	for _, value := range []string{"", "bad login", "Имя", "user/name", "user\n"} {
		if _, err := svc.CreateUser(CreateUserInput{Username: value}); err == nil {
			t.Errorf("accepted invalid login %q", value)
		}
		if _, err := svc.Enroll(context.Background(), EnrollmentInput{Username: "valid_user", ConnectionName: value}); err == nil {
			t.Errorf("accepted invalid connection name %q", value)
		}
	}
	if err := (EnrollmentInput{Username: "User_1", ConnectionName: "Phone_1.test"}).Validate(); err != nil {
		t.Fatal(err)
	}
}
