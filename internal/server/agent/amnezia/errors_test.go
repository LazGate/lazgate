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

func TestPrepareFailureDoesNotInventDownloadError(t *testing.T) {
	for _, tc := range []struct {
		reason string
		code   InstallFailureCode
	}{
		{"sh: sudo: Argument list too long", "INSTALLER_FAILED"},
		{"permission denied", "INSTALLER_FAILED"},
		{"INSTALLER_DOWNLOAD_FAILED: curl exit 22", "INSTALLER_DOWNLOAD_FAILED"},
		{"INSTALLER_CHECKSUM_FAILED", "INSTALLER_CHECKSUM_FAILED"},
		{"DKMS_BUILD_FAILED", "DKMS_BUILD_FAILED"},
	} {
		if got := awgFailureCode("awg.install.prepare", errors.New(tc.reason)); got != tc.code {
			t.Fatalf("%s: %s", tc.reason, got)
		}
	}
}
