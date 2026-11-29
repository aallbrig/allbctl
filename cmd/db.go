package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"github.com/aallbrig/allbctl/pkg/fsscan"
	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/redact"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// Names and arguments shared by several database configurations.
const (
	dbPostgres         = "postgres"
	cliVersionFlag     = "--version"
	dbShortVersionFlag = "-version"
	dbProcessFinder    = "pgrep"
	dbStatusInstalled  = "installed"
	dbStatusRunning    = "running"
)

var (
	dbDetailFlag bool
)

// DbCmd represents the db command
var DbCmd = &cobra.Command{
	Use:   "db [database]",
	Short: "Display detected databases and their information",
	Long: `Display detected database management systems (DBMS) and their information.

Shows database clients, versions, running status, and database files.

Examples:
  allbctl status db                  # Show all detected databases
  allbctl status db sqlite3          # Show only SQLite3 info
  allbctl status db postgres         # Show only PostgreSQL info
  allbctl status db --detail         # Show detailed info for all databases
  allbctl status db sqlite3 --detail # Show detailed SQLite3 info with .db files`,
	Args: atMostOneArg,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.db")
		defer span.End()

		if jsonRequested() {
			only := ""
			if len(args) > 0 {
				only = args[0]
			}
			data, err := gatherDatabasesData(ctx, only, dbDetailFlag)
			if err != nil {
				return err
			}
			return emitJSON(cmd, outputschema.KindStatusDatabases, &data)
		}

		if len(args) > 0 {
			dbName := args[0]
			span.SetAttributes(attribute.String("db.filter", dbName))
			if err := showDatabaseInfo(ctx, dbName, dbDetailFlag); err != nil {
				return err
			}
			telemetry.Logger.InfoContext(ctx, "status.db",
				"database", dbName,
				"detail", dbDetailFlag,
			)
			return nil
		}

		detected := detectAllDatabases(ctx)
		fmt.Print(formatAllDatabases(detected, dbDetailFlag))

		detectedNames := databaseNames(detected)
		telemetry.Logger.InfoContext(ctx, "status.db",
			"detected_count", len(detectedNames),
			"databases", detectedNames,
			"detail", dbDetailFlag,
		)
		span.SetAttributes(
			attribute.Int("db.detected_count", len(detectedNames)),
			attribute.StringSlice("db.databases", detectedNames),
		)
		return nil
	},
}

func init() {
	DbCmd.Flags().BoolVarP(&dbDetailFlag, "detail", "d", false, "Show detailed information including database files and environment variables")
}

// DatabaseInfo describes one database system found on the host.
type DatabaseInfo struct {
	Name          string
	ClientBinary  string
	ServerBinary  string
	ClientVersion string
	ServerVersion string
	IsRunning     bool
	DatabaseFiles []string
	// EnvVars holds raw values; redact them before display.
	EnvVars       map[string]string
	OtherBinaries []string
}

// databaseConfig says how to detect one database system.
type databaseConfig struct {
	clientBinary string
	serverBinary string
	// versionArgs make either binary print its version.
	versionArgs []string
	// serverVersionArgs make the server binary print its version when it
	// does not understand versionArgs.
	serverVersionArgs []string
	// serverCheck is a command that succeeds when the server is running.
	serverCheck    []string
	fileExtensions []string
	envVarPrefixes []string
}

// Database configurations
var databaseConfigs = map[string]databaseConfig{
	"sqlite3": {
		clientBinary:   "sqlite3",
		versionArgs:    []string{cliVersionFlag},
		fileExtensions: []string{".db", ".sqlite", ".sqlite3"},
		envVarPrefixes: []string{"SQLITE_"},
	},
	"mysql": {
		clientBinary:   "mysql",
		serverBinary:   "mysqld",
		versionArgs:    []string{cliVersionFlag},
		serverCheck:    []string{dbProcessFinder, "-x", "mysqld"},
		envVarPrefixes: []string{"MYSQL_"},
	},
	"mariadb": {
		clientBinary:   "mariadb",
		serverBinary:   "mariadbd",
		versionArgs:    []string{cliVersionFlag},
		serverCheck:    []string{dbProcessFinder, "-x", "mariadbd"},
		envVarPrefixes: []string{"MYSQL_", "MARIADB_"},
	},
	dbPostgres: {
		clientBinary:   "psql",
		serverBinary:   dbPostgres,
		versionArgs:    []string{cliVersionFlag},
		serverCheck:    []string{dbProcessFinder, "-x", dbPostgres},
		envVarPrefixes: []string{"PG", "POSTGRES_"},
	},
	"mongodb": {
		clientBinary:   "mongosh",
		serverBinary:   "mongod",
		versionArgs:    []string{cliVersionFlag},
		serverCheck:    []string{dbProcessFinder, "-x", "mongod"},
		envVarPrefixes: []string{"MONGO_"},
	},
	"redis": {
		clientBinary:   "redis-cli",
		serverBinary:   "redis-server",
		versionArgs:    []string{cliVersionFlag},
		serverCheck:    []string{dbProcessFinder, "-x", "redis-server"},
		envVarPrefixes: []string{"REDIS_"},
	},
	"cassandra": {
		clientBinary: "cqlsh",
		serverBinary: "cassandra",
		versionArgs:  []string{cliVersionFlag},
		// The launcher script parses its arguments with getopt and knows
		// no long options: -v is the only way to ask for the version.
		serverVersionArgs: []string{"-v"},
		serverCheck:       []string{dbProcessFinder, "-f", "cassandra"},
		envVarPrefixes:    []string{"CASSANDRA_"},
	},
	"oracle": {
		clientBinary:   "sqlplus",
		versionArgs:    []string{dbShortVersionFlag},
		envVarPrefixes: []string{"ORACLE_", "TNS_"},
	},
	"sqlserver": {
		clientBinary:   "sqlcmd",
		versionArgs:    []string{"-?"},
		envVarPrefixes: []string{"MSSQL_"},
	},
}

// serverVersionCommand returns the arguments that make the server binary
// print its version.
func (c databaseConfig) serverVersionCommand() []string {
	if len(c.serverVersionArgs) > 0 {
		return c.serverVersionArgs
	}
	return c.versionArgs
}

// knownDatabaseNames returns every configured database name, sorted, so
// that output order does not depend on map iteration.
func knownDatabaseNames() []string {
	names := make([]string, 0, len(databaseConfigs))
	for name := range databaseConfigs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// detectDatabase reports on one database system, or nil when its client
// is not installed (or the name is not a known database).
func detectDatabase(ctx context.Context, dbName string) *DatabaseInfo {
	info := detectDatabaseTools(ctx, dbName)
	if info == nil {
		return nil
	}
	// Find database files (only for file-based databases)
	if extensions := databaseConfigs[dbName].fileExtensions; len(extensions) > 0 {
		info.DatabaseFiles = findDatabaseFiles(extensions)
	}
	return info
}

// detectDatabaseTools is detectDatabase without the search for database
// files under ~/src, which takes longer than everything else together and
// which the "Databases:" line of `allbctl status` does not show.
func detectDatabaseTools(ctx context.Context, dbName string) *DatabaseInfo {
	config, known := databaseConfigs[dbName]
	if !known {
		return nil
	}

	clientPath, err := exec.LookPath(config.clientBinary)
	if err != nil {
		return nil // Client not installed
	}

	info := &DatabaseInfo{
		Name:          dbName,
		ClientBinary:  clientPath,
		ClientVersion: binaryVersion(ctx, config.clientBinary, config.versionArgs),
		ServerBinary:  config.serverBinary,
		EnvVars:       envVarsWithPrefixes(os.Environ(), config.envVarPrefixes),
		OtherBinaries: []string{},
	}

	if config.serverBinary != "" {
		detectDatabaseServer(ctx, config, info)
	}
	return info
}

// detectDatabaseServer fills in the server binary's location and version
// and whether a server process is running.
func detectDatabaseServer(ctx context.Context, config databaseConfig, info *DatabaseInfo) {
	if serverPath, err := exec.LookPath(config.serverBinary); err == nil {
		info.ServerBinary = serverPath
		// Often the same as the client's.
		info.ServerVersion = binaryVersion(ctx, config.serverBinary, config.serverVersionCommand())
	}

	if len(config.serverCheck) > 0 {
		info.IsRunning = proc.Run(ctx, config.serverCheck[0], config.serverCheck[1:]...) == nil
	}
}

// binaryVersion runs binary with versionArgs and returns what it printed,
// or "" when there are no arguments to ask with or the command fails.
func binaryVersion(ctx context.Context, binary string, versionArgs []string) string {
	if len(versionArgs) == 0 {
		return ""
	}
	output, err := cachedVersionOutput(ctx, binary, versionArgs...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

// envVarsWithPrefixes picks the "KEY=value" entries of environ whose key
// starts with one of prefixes.
func envVarsWithPrefixes(environ, prefixes []string) map[string]string {
	matched := make(map[string]string)
	for _, entry := range environ {
		key, value, found := strings.Cut(entry, "=")
		if found && hasAnyPrefix(key, prefixes) {
			matched[key] = value
		}
	}
	return matched
}

// databaseFileScanBudget caps how long status spends looking for database
// files under ~/src. The scan is best-effort: a partial answer in bounded
// time beats a complete answer that stalls the whole command.
const databaseFileScanBudget = 3 * time.Second

// databaseFileExtensions is every extension any file-based database declares.
func databaseFileExtensions() []string {
	var extensions []string
	for _, config := range databaseConfigs {
		extensions = append(extensions, config.fileExtensions...)
	}
	return extensions
}

// scanDatabaseFiles walks ~/src once per process, for all database types at
// once, and returns the matches grouped by extension.
var scanDatabaseFiles = sync.OnceValue(func() map[string][]string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), databaseFileScanBudget)
	defer cancel()

	found, _ := fsscan.FindByExtension(ctx, filepath.Join(homeDir, "src"), databaseFileExtensions(), fsscan.Options{})
	return found
})

func findDatabaseFiles(extensions []string) []string {
	byExtension := scanDatabaseFiles()

	total := 0
	for _, ext := range extensions {
		total += len(byExtension[strings.ToLower(ext)])
	}

	files := make([]string, 0, total)
	for _, ext := range extensions {
		files = append(files, byExtension[strings.ToLower(ext)]...)
	}
	sort.Strings(files)
	return files
}

// showDatabaseInfo prints what is known about one database. A name allbctl
// does not know is a usage error; a known database that is not installed is
// a failure, because the caller asked about it specifically.
func showDatabaseInfo(ctx context.Context, dbName string, detailed bool) error {
	if _, known := databaseConfigs[dbName]; !known {
		return unknownDatabaseError(dbName)
	}

	info := detectDatabase(ctx, dbName)
	if info == nil {
		return databaseNotDetectedError(dbName)
	}

	fmt.Print(formatDatabaseInfo(info, detailed, userHomeDir()))
	return nil
}

// userHomeDir returns the home directory, or "" when it cannot be found.
func userHomeDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return homeDir
}

// detectAllDatabases reports on every known database whose client is
// installed, in name order.
func detectAllDatabases(ctx context.Context) []*DatabaseInfo {
	return detectDatabases(ctx, knownDatabaseNames(), detectDatabase)
}

// detectDatabases probes the named databases concurrently, at most
// statusProbeWorkers at a time, and returns those that were found in the
// order of names. detect returns nil for a database that is not installed.
func detectDatabases(ctx context.Context, names []string, detect func(ctx context.Context, name string) *DatabaseInfo) []*DatabaseInfo {
	var detected []*DatabaseInfo
	for _, info := range mapConcurrently(ctx, statusProbeWorkers, names, detect) {
		if info != nil {
			detected = append(detected, info)
		}
	}
	return detected
}

func databaseNames(databases []*DatabaseInfo) []string {
	names := make([]string, 0, len(databases))
	for _, info := range databases {
		names = append(names, info.Name)
	}
	return names
}

// formatAllDatabases renders `status db`: one summary line per database,
// or with detailed set, a full block each followed by a roll-up line.
func formatAllDatabases(databases []*DatabaseInfo, detailed bool) string {
	if len(databases) == 0 {
		return "No databases detected\n"
	}

	var b strings.Builder
	if !detailed {
		for _, info := range databases {
			b.WriteString(formatDatabaseSummary(info))
		}
		return b.String()
	}

	homeDir := userHomeDir()
	for i, info := range databases {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(formatDatabaseInfo(info, true, homeDir))
	}
	fmt.Fprintf(&b, "\nDatabases detected: %s\n", strings.Join(databaseNames(databases), ", "))
	return b.String()
}

// formatDatabaseSummary renders the one-line summary of a database.
func formatDatabaseSummary(info *DatabaseInfo) string {
	status := dbStatusInstalled
	if info.IsRunning {
		status = dbStatusRunning
	}

	fileCount := ""
	if len(info.DatabaseFiles) > 0 {
		fileCount = ", " + quantity(len(info.DatabaseFiles), ".db file")
	}

	return fmt.Sprintf("%-12s %-10s %s%s\n", info.Name+":", status, summaryVersion(info), fileCount)
}

// dbVersionUnknown is shown in the summary for a client whose version
// output holds no version number.
const dbVersionUnknown = "version unknown"

// summaryVersion is the version number shown for a database in the summary
// list: the same one as on the "Databases:" line of `allbctl status` (see
// extractDatabaseVersion), not the client's whole banner.
func summaryVersion(info *DatabaseInfo) string {
	if version := extractDatabaseVersion(info.Name, info.ClientVersion); version != "" {
		return version
	}
	return dbVersionUnknown
}

// formatDatabaseInfo renders the full block for one database. homeDir, when
// not empty, is abbreviated to "~" in file paths.
func formatDatabaseInfo(info *DatabaseInfo, detailed bool, homeDir string) string {
	var b strings.Builder

	// Capitalize first letter (simple replacement for deprecated strings.Title)
	displayName := strings.ToUpper(info.Name[:1]) + info.Name[1:]
	fmt.Fprintf(&b, "%s:\n", displayName)
	b.WriteString("----------------------------------------\n")

	fmt.Fprintf(&b, "  Client Binary:  %s\n", info.ClientBinary)
	if info.ClientVersion != "" {
		fmt.Fprintf(&b, "  Client Version: %s\n", info.ClientVersion)
	}

	writeDatabaseServer(&b, info)

	switch {
	case detailed:
		writeDatabaseFiles(&b, info.DatabaseFiles, homeDir)
		writeDatabaseEnvVars(&b, info.EnvVars)
	case len(info.DatabaseFiles) > 0:
		fmt.Fprintf(&b, "  Database Files: %d found in ~/src\n", len(info.DatabaseFiles))
	}
	return b.String()
}

func writeDatabaseServer(b *strings.Builder, info *DatabaseInfo) {
	if info.ServerBinary == "" {
		return
	}
	fmt.Fprintf(b, "  Server Binary:  %s\n", info.ServerBinary)
	if info.ServerVersion != "" && info.ServerVersion != info.ClientVersion {
		fmt.Fprintf(b, "  Server Version: %s\n", info.ServerVersion)
	}
	if info.IsRunning {
		b.WriteString("  Status:         RUNNING\n")
	} else {
		b.WriteString("  Status:         not running\n")
	}
}

func writeDatabaseFiles(b *strings.Builder, files []string, homeDir string) {
	if len(files) == 0 {
		return
	}
	fmt.Fprintf(b, "  Database Files: (%d found in ~/src)\n", len(files))
	for _, file := range files {
		if homeDir != "" {
			file = strings.Replace(file, homeDir, "~", 1)
		}
		fmt.Fprintf(b, "    - %s\n", file)
	}
}

// writeDatabaseEnvVars lists the database-related environment variables in
// key order, with credential-shaped values masked.
func writeDatabaseEnvVars(b *strings.Builder, envVars map[string]string) {
	if len(envVars) == 0 {
		return
	}
	b.WriteString("  Environment Variables:\n")
	keys := make([]string, 0, len(envVars))
	for key := range envVars {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(b, "    %s=%s\n", key, redact.EnvValue(key, envVars[key]))
	}
}

// formatDatabaseStatusLine renders the "Databases:" line of `allbctl
// status`, or "" when no database was detected. describeVersion decorates
// a database's version number (e.g. with an available-update marker).
func formatDatabaseStatusLine(databases []*DatabaseInfo, describeVersion func(name, version string) string) string {
	if len(databases) == 0 {
		return ""
	}

	entries := make([]string, 0, len(databases))
	for _, info := range databases {
		entry := info.Name
		if version := extractDatabaseVersion(info.Name, info.ClientVersion); version != "" {
			entry = fmt.Sprintf("%s (%s)", info.Name, describeVersion(info.Name, version))
		}
		if info.IsRunning {
			entry += " [running]"
		}
		entries = append(entries, entry)
	}
	return fmt.Sprintf("Databases: %s\n", strings.Join(entries, ", "))
}

// databaseVersionExtractors pull the bare version number out of the version
// output of the clients and servers whose banner needs more than "the first
// word that looks like a version" (see extractDatabaseVersion).
var databaseVersionExtractors = map[string]func(output string) string{
	// "mysql  Ver 8.0.39 for Linux..." and
	// "/usr/sbin/mysqld  Ver 8.0.36 for Linux..." -> the word after "Ver".
	"mysql": mysqlClientVersion,
	// "... Distrib 10.11.6-MariaDB, ..." and
	// "mariadbd  Ver 10.11.6-MariaDB-0+deb12u1 for ..." -> "10.11.6".
	"mariadb": mariadbClientVersion,
	// "psql (PostgreSQL) 16.6 (Ubuntu ...)", "postgres (PostgreSQL) 16.2".
	dbPostgres: psqlVersion,
	// "db version v7.0.5\nBuild Info: {...}" (mongod) -> "7.0.5".
	"mongodb": labelledVersion("db version "),
	// "Redis server v=7.2.4 sha=00000000:0 malloc=..." -> "7.2.4".
	"redis": labelledVersion("v="),
	// "SQL*Plus: Release 21.0.0.0.0 ...\nVersion 21.3.0.0.0" -> "21.3.0.0.0".
	"oracle": versionAfterVersion,
	// "Version 16.0.1000.6 Linux" (ODBC sqlcmd), "Version: v1.8.0" (go-sqlcmd).
	"sqlserver": versionAfterVersion,
}

// extractDatabaseVersion extracts the version number from the version
// output of a database's client or server, or "" when it holds none. It is
// the one place that decides which version of a database is shown: the
// summary list of `status db`, the "Databases:" line of `status` and the
// JSON documents all go through it.
func extractDatabaseVersion(dbName, versionOutput string) string {
	versionOutput = strings.TrimSpace(versionOutput)
	if extract, special := databaseVersionExtractors[dbName]; special {
		if version := extract(versionOutput); isVersionLike(version) {
			return version
		}
	}
	// "3.45.1 2024-01-30 ..." (sqlite3), "redis-cli 7.0.15", "cqlsh 6.1.0",
	// "2.3.7" (mongosh), "4.1.3" (cassandra -v).
	return firstVersionLikeWord(versionOutput)
}

// labelledVersion returns an extractor for the word that follows label,
// without the "v" some tools put in front of the number.
func labelledVersion(label string) func(output string) string {
	return func(output string) string {
		return strings.TrimPrefix(wordAfter(output, label), "v")
	}
}

func firstField(output string) string {
	if fields := strings.Fields(output); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

// wordAfter returns the first word following marker, or "" when output
// does not contain marker.
func wordAfter(output, marker string) string {
	_, after, found := strings.Cut(output, marker)
	if !found {
		return ""
	}
	return firstField(after)
}

// mysqlClientVersion returns the word after "Ver " in a mysql banner.
func mysqlClientVersion(output string) string {
	return wordAfter(output, "Ver ")
}

// mariadbClientVersion returns the release a MariaDB client belongs to. Its
// banner also carries the client protocol version ("Ver 15.1", "client
// 15.2"), which is not what anyone calls the MariaDB version:
//
//	mariadb  Ver 15.1 Distrib 10.11.6-MariaDB, for debian-linux-gnu (x86_64)
//	mariadb from 11.4.2-MariaDB, client 15.2 for osx10.19 (arm64)
func mariadbClientVersion(output string) string {
	for _, marker := range []string{"Distrib ", "from "} {
		if release := wordAfter(output, marker); release != "" {
			return mariadbRelease(release)
		}
	}
	return mariadbRelease(mysqlClientVersion(output))
}

// mariadbRelease strips what MariaDB and its packagers append to the
// release number: "10.11.6-MariaDB," and "10.11.6-MariaDB-0+deb12u1" are
// both release 10.11.6.
func mariadbRelease(word string) string {
	release, _, _ := strings.Cut(word, "-MariaDB")
	return strings.TrimRight(release, ",")
}

// psqlVersion returns the word following "(PostgreSQL)" in psql's banner;
// distributions append their own package version in parentheses after it.
func psqlVersion(output string) string {
	return wordAfter(output, "(PostgreSQL)")
}

// versionAfterVersion returns the word after a line's leading "Version" or
// "Version:" label, without a leading "v".
func versionAfterVersion(output string) string {
	for line := range strings.SplitSeq(output, "\n") {
		rest, found := strings.CutPrefix(strings.TrimSpace(line), "Version")
		if !found || rest == "" || (rest[0] != ' ' && rest[0] != ':') {
			continue
		}
		return strings.TrimPrefix(firstField(strings.TrimPrefix(rest, ":")), "v")
	}
	return ""
}

// firstVersionLikeWord returns the first word that starts with a digit and
// contains a dot.
func firstVersionLikeWord(output string) string {
	for word := range strings.FieldsSeq(output) {
		if strings.Contains(word, ".") && word[0] >= '0' && word[0] <= '9' {
			return word
		}
	}
	return ""
}
