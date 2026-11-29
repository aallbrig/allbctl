package osagnostic

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

const testEnvVarKey = "ALLBCTL_TEST_EXPECTED_ENV_VAR"

// unsetEnv removes testEnvVarKey for the duration of the test, restoring any
// previous value afterwards.
func unsetEnv(t *testing.T) {
	t.Helper()
	t.Setenv(testEnvVarKey, "") // registers restoration of the original state
	if err := os.Unsetenv(testEnvVarKey); err != nil {
		t.Fatalf("unsetenv %s: %v", testEnvVarKey, err)
	}
}

// callbacks returns an ExpectedEnvVar whose callbacks count their calls and
// return the given errors.
func callbacks(installErr, uninstallErr error) (envVar ExpectedEnvVar, installs, uninstalls *int) {
	installs, uninstalls = new(int), new(int)
	envVar = ExpectedEnvVar{
		Key:         testEnvVarKey,
		OnInstall:   func() error { *installs++; return installErr },
		OnUninstall: func() error { *uninstalls++; return uninstallErr },
	}
	return envVar, installs, uninstalls
}

func TestExpectedEnvVar_Validate(t *testing.T) {
	envVar := ExpectedEnvVar{Key: testEnvVarKey}

	t.Run("set", func(t *testing.T) {
		t.Setenv(testEnvVarKey, "value")

		out, err := envVar.Validate(context.Background())
		if err != nil {
			t.Errorf("Validate() error = %v, want nil", err)
		}
		if got, want := out.String(), "PRESENT Envvar "+testEnvVarKey; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("set but empty still counts", func(t *testing.T) {
		t.Setenv(testEnvVarKey, "")

		if _, err := envVar.Validate(context.Background()); err != nil {
			t.Errorf("Validate() error = %v, want nil", err)
		}
	})

	t.Run("unset", func(t *testing.T) {
		unsetEnv(t)

		out, err := envVar.Validate(context.Background())
		if !errors.Is(err, ErrEnvVarMissing) {
			t.Errorf("Validate() error = %v, want ErrEnvVarMissing", err)
		}
		if got, want := out.String(), "MISSING Envvar "+testEnvVarKey; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})
}

func TestExpectedEnvVar_Install(t *testing.T) {
	t.Run("does nothing when already set", func(t *testing.T) {
		t.Setenv(testEnvVarKey, "value")
		envVar, installs, _ := callbacks(errors.New("must not be called"), nil)

		if _, err := envVar.Install(context.Background()); err != nil {
			t.Errorf("Install() error = %v, want nil", err)
		}
		if *installs != 0 {
			t.Errorf("OnInstall called %d time(s), want 0", *installs)
		}
	})

	t.Run("runs the callback when unset", func(t *testing.T) {
		unsetEnv(t)
		want := errors.New("install failed")
		envVar, installs, _ := callbacks(want, nil)

		if _, err := envVar.Install(context.Background()); !errors.Is(err, want) {
			t.Errorf("Install() error = %v, want the callback's error", err)
		}
		if *installs != 1 {
			t.Errorf("OnInstall called %d time(s), want 1", *installs)
		}
	})

	t.Run("fails without a callback", func(t *testing.T) {
		unsetEnv(t)

		_, err := ExpectedEnvVar{Key: testEnvVarKey}.Install(context.Background())
		if err == nil || !strings.Contains(err.Error(), "no install lambda defined") {
			t.Errorf("Install() error = %v, want a 'no install lambda' error", err)
		}
	})
}

func TestExpectedEnvVar_Uninstall(t *testing.T) {
	t.Run("runs the callback when set", func(t *testing.T) {
		t.Setenv(testEnvVarKey, "value")
		want := errors.New("uninstall failed")
		envVar, _, uninstalls := callbacks(nil, want)

		if _, err := envVar.Uninstall(context.Background()); !errors.Is(err, want) {
			t.Errorf("Uninstall() error = %v, want the callback's error", err)
		}
		if *uninstalls != 1 {
			t.Errorf("OnUninstall called %d time(s), want 1", *uninstalls)
		}
	})

	t.Run("does nothing when already unset", func(t *testing.T) {
		unsetEnv(t)
		envVar, _, uninstalls := callbacks(nil, errors.New("must not be called"))

		if _, err := envVar.Uninstall(context.Background()); err != nil {
			t.Errorf("Uninstall() error = %v, want nil", err)
		}
		if *uninstalls != 0 {
			t.Errorf("OnUninstall called %d time(s), want 0", *uninstalls)
		}
	})

	t.Run("fails without a callback", func(t *testing.T) {
		t.Setenv(testEnvVarKey, "value")

		_, err := ExpectedEnvVar{Key: testEnvVarKey}.Uninstall(context.Background())
		if err == nil || !strings.Contains(err.Error(), "no uninstall lambda defined") {
			t.Errorf("Uninstall() error = %v, want a 'no uninstall lambda' error", err)
		}
	})
}
