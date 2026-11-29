package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/redact"
)

// gatherDatabasesData reports on every known database, or on only when it
// names one. A database named explicitly must be installed: the errors are
// those of the text output.
func gatherDatabasesData(ctx context.Context, only string, detailed bool) (output.DatabasesData, error) {
	names := knownDatabaseNames()
	if only != "" {
		if _, known := databaseConfigs[only]; !known {
			return output.DatabasesData{}, unknownDatabaseError(only)
		}
		names = []string{only}
	}

	detected := mapConcurrently(ctx, statusProbeWorkers, names, detectDatabase)
	if only != "" && detected[0] == nil {
		return output.DatabasesData{}, databaseNotDetectedError(only)
	}

	queries := make([]versionQuery, 0, len(names))
	for i, name := range names {
		queries = append(queries, versionQuery{Name: name, Version: databaseVersionNumber(name, detected[i])})
	}
	return databasesData(names, detected, lookupUpdates(ctx, queries), detailed), nil
}

func unknownDatabaseError(name string) error {
	return usageErrorf("unknown database %q (known: %s)", name, strings.Join(knownDatabaseNames(), ", "))
}

func databaseNotDetectedError(name string) error {
	return fmt.Errorf("database %q not detected on this system", name)
}

// databaseVersionNumber is the client's bare version number, or "" when
// the database is not installed or its version cannot be read.
func databaseVersionNumber(name string, info *DatabaseInfo) string {
	if info == nil {
		return ""
	}
	return extractDatabaseVersion(name, info.ClientVersion)
}

// databasesData converts what was detected for each of names; detected[i]
// is nil for a database that is not installed.
func databasesData(names []string, detected []*DatabaseInfo, updates toolUpdates, detailed bool) output.DatabasesData {
	databases := make([]output.Database, 0, len(names))
	for i, name := range names {
		databases = append(databases, databaseData(name, databaseConfigs[name], detected[i], updates, detailed))
	}
	return output.DatabasesData{Databases: databases}
}

// databaseData converts one database. The file list and the environment
// are only included when detailed is set, as in the text output.
func databaseData(name string, config databaseConfig, info *DatabaseInfo, updates toolUpdates, detailed bool) output.Database {
	data := output.Database{
		Name:   name,
		Client: output.DatabaseClient{Binary: config.clientBinary},
	}
	if config.serverBinary != "" {
		data.Server = &output.DatabaseServer{Binary: config.serverBinary}
	}
	if info == nil {
		return data
	}

	version := databaseVersionNumber(name, info)
	data.Installed = true
	data.Running = info.IsRunning
	data.Version = output.String(version)
	data.Update = updateData(updates[versionQuery{Name: name, Version: version}])
	data.Client.Path = output.String(info.ClientBinary)
	data.FileCount = len(info.DatabaseFiles)

	// Until the server is found on PATH, ServerBinary holds its bare name.
	if data.Server != nil && info.ServerBinary != config.serverBinary {
		data.Server.Path = output.String(info.ServerBinary)
		data.Server.Version = output.String(extractDatabaseVersion(name, info.ServerVersion))
	}

	if detailed {
		for _, file := range info.DatabaseFiles {
			data.Files = append(data.Files, filepath.ToSlash(file))
		}
		data.Environment = environmentData(info.EnvVars)
	}
	return data
}

// environmentData lists environment variables by name with every value
// passed through pkg/redact, exactly as the text output prints them.
func environmentData(envVars map[string]string) []output.EnvVar {
	keys := make([]string, 0, len(envVars))
	for key := range envVars {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	variables := make([]output.EnvVar, 0, len(keys))
	for _, key := range keys {
		value := redact.EnvValue(key, envVars[key])
		variables = append(variables, output.EnvVar{Name: key, Value: value, Redacted: value != envVars[key]})
	}
	return variables
}
