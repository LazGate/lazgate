package model

import "testing"

func TestValidateName(t *testing.T) {
	for _, value := range []string{"User_1", "server.example", "Phone-2", "A", "_.-"} {
		if err := ValidateName("name", value); err != nil {
			t.Errorf("valid %q: %v", value, err)
		}
	}
	for _, value := range []string{"", " ", "User Name", " user", "user ", "Имя", "a/b", "a@b", "a\n", "x\x00", "é", "１"} {
		if err := ValidateName("name", value); err == nil {
			t.Errorf("accepted invalid name %q", value)
		}
	}
}
