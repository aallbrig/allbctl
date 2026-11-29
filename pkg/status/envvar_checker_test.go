package status

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fakeKey = "TESTING_allbctl_envvar_key"
const fakeValue = "dummy fake value"

func TestCheckerCanFindExistingEnvVar(t *testing.T) {
	t.Setenv(fakeKey, fakeValue)
	checker := NewEnvironmentVariableChecker()

	result, err := checker.Check(fakeKey)
	require.NoError(t, err)

	assert.True(t, result.Exists)
	assert.Equal(t, fakeKey, result.Name)
}

func TestCheckerReportsMissingEnvVar(t *testing.T) {
	checker := NewEnvironmentVariableChecker()

	result, err := checker.Check("TESTING_allbctl_envvar_never_set")
	require.NoError(t, err)

	assert.False(t, result.Exists)
}

func TestCheckerCheckResult_CanOutputStringRepresentation(t *testing.T) {
	t.Setenv(fakeKey, fakeValue)
	sut := NewEnvironmentVariableChecker()

	result, err := sut.Check(fakeKey)
	require.NoError(t, err)

	assert.Equal(t, fmt.Sprintf("ConfigName: %s\tExists: %t", fakeKey, true), result.String())
}
