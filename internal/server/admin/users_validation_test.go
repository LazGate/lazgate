package admin

import (
	"context"
	"laz/internal/common/util"
	"testing"
)

func TestNamesAreValidatedBeforeUserCreation(t *testing.T) {
	svc := NewUsers(nil, nil)
	for _, value := range []string{"", "bad login", "Имя", "user/name", "user\n"} {
		if _, err := svc.CreateUser(CreateUserInput{Username: value}); err == nil {
			t.Errorf("accepted invalid login %q", value)
		}
		if _, err := svc.Enroll(context.Background(), EnrollmentInput{Username: "valid_user", ConnectionName: value, NodeIDs: []util.UUID{userTestUUID("node")}}); err == nil {
			t.Errorf("accepted invalid connection name %q", value)
		}
	}
	if err := (EnrollmentInput{Username: "User_1", ConnectionName: "Phone_1.test", NodeIDs: []util.UUID{userTestUUID("node")}}).Validate(); err != nil {
		t.Fatal(err)
	}
}
