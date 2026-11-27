package amnezia

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
)

func TestInstallErrorsKeepCodesWithoutLeakingDetails(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("wrapped: %w", &InstallError{Code: "DKMS_BUILD_FAILED", detail: "private-key=sensitive"}), "DKMS_BUILD_FAILED"},
		{errors.New("DKMS_BUILD_FAILED: private-key=sensitive"), "AWG_PROVISIONING_FAILED"},
	} {
		handler := AWGInstallHandler{Installer: awgStepExecutor(func(_ context.Context, _ string, state AWGState) (AWGStepResult, error) {
			return AWGStepResult{State: state}, tc.err
		})}
		result, err := handler.Handle(context.Background(), NewAWGInstallMessage(util.New(), AWGState{Deadline: time.Now().Add(time.Hour)}))
		if err != nil || result.Status != queue.StatusFailed || result.PublicReason != tc.code {
			t.Fatalf("%+v %v", result, err)
		}
		if strings.Contains(string(result.Output)+fmt.Sprint(result.Events), "sensitive") {
			t.Fatal("native detail escaped into queue result")
		}
	}
}
func TestEarlyInstallFailuresAreTyped(t *testing.T) {
	for _, tc := range []struct {
		step  string
		state AWGState
		code  InstallFailureCode
	}{
		{"awg.install.prepare", AWGState{Deadline: time.Now().Add(-time.Second)}, "REBOOT_TIMEOUT"},
		{"awg.install.launch", AWGState{Deadline: time.Now().Add(time.Hour), Runs: 4}, "INSTALLER_FAILED"},
	} {
		_, err := (&Installer{}).ExecuteAWGStep(context.Background(), tc.step, tc.state)
		var failure *InstallError
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Fatalf("%v", err)
		}
	}
}
