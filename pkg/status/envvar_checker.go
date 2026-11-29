package status

import (
	"fmt"
	"os"
)

// CheckEnvVarResult is the outcome of looking up one environment variable.
type CheckEnvVarResult struct {
	Name   string
	Exists bool
}

func (result CheckEnvVarResult) String() string {
	return fmt.Sprintf("ConfigName: %s\tExists: %t", result.Name, result.Exists)
}

// EnvironmentVariableChecker reports whether environment variables are set.
type EnvironmentVariableChecker struct{}

// NewEnvironmentVariableChecker returns an EnvironmentVariableChecker.
func NewEnvironmentVariableChecker() *EnvironmentVariableChecker {
	return &EnvironmentVariableChecker{}
}

// Check reports whether envVarName is set in the process environment. A
// variable set to the empty string counts as existing. The error is always
// nil; it is part of the signature so other checkers can share it.
func (checker EnvironmentVariableChecker) Check(envVarName string) (*CheckEnvVarResult, error) {
	_, exists := os.LookupEnv(envVarName)
	return &CheckEnvVarResult{
		Name:   envVarName,
		Exists: exists,
	}, nil
}
