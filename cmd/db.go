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
	"github.com/aallbrig/allbctl/pkg/redact"
	"github.com/aallbrig/allbctl/pkg/telemetry"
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
	Run: func(cmd *cobra.Command, args []string) {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.db")
		defer span.End()

		if len(args) > 0 {
			dbName := args[0]
			showDatabaseInfo(dbName, dbDetailFlag)
			telemetry.Logger.InfoContext(ctx, "status.db",
				"database", dbName,
				"detail", dbDetailFlag,
			)
			span.SetAttributes(attribute.String("db.filter", dbName))
		} else {
			// Detect all for telemetry before showing
			var detectedNames []string
			for dbName := range databaseConfigs {
				if info := detectDatabase(dbName); info != nil {
					detectedNames = append(detectedNames, dbName)
				}
			}
			showAllDatabases(dbDetailFlag)
			telemetry.Logger.InfoContext(ctx, "status.db",
				"detected_count", len(detectedNames),
				"databases", detectedNames,
				"detail", dbDetailFlag,
			)
			span.SetAttributes(
				attribute.Int("db.detected_count", len(detectedNames)),
				attribute.StringSlice("db.databases", detectedNames),
			)
		}
	},
}

func init() {
	DbCmd.Flags().BoolVarP(&dbDetailFlag, "detail", "d", false, "Show detailed information including database files and environment variables")
}

type DatabaseInfo struct {
	Name          string
	ClientBinary  string
	ServerBinary  string
	ClientVersion string
	ServerVersion string
	IsRunning     bool
	DatabaseFiles []string
	EnvVars       map[string]string
	OtherBinaries []string
}

// Database configurations
var databaseConfigs = map[string]struct {
	clientBinary   string
	serverBinary   string
	versionArgs    []string
	serverCheck    []string
	fileExtensions []string
	envVarPrefixes []string
}{
	"sqlite3": {
		clientBinary:   "sqlite3",
		versionArgs:    []string{"--version"},
		fileExtensions: []string{".db", ".sqlite", ".sqlite3"},
		envVarPrefixes: []string{"SQLITE_"},
	},
	"mysql": {
		clientBinary:   "mysql",
		serverBinary:   "mysqld",
		versionArgs:    []string{"--version"},
		serverCheck:    []string{"pgrep", "-x", "mysqld"},
		envVarPrefixes: []string{"MYSQL_"},
	},
	"mariadb": {
		clientBinary:   "mariadb",
		serverBinary:   "mariadbd",
		versionArgs:    []string{"--version"},
		serverCheck:    []string{"pgrep", "-x", "mariadbd"},
		envVarPrefixes: []string{"MYSQL_", "MARIADB_"},
	},
	"postgres": {
		clientBinary:   "psql",
		serverBinary:   "postgres",
		versionArgs:    []string{"--version"},
		serverCheck:    []string{"pgrep", "-x", "postgres"},
		envVarPrefixes: []string{"PG", "POSTGRES_"},
	},
	"mongodb": {
		clientBinary:   "mongosh",
		serverBinary:   "mongod",
		versionArgs:    []string{"--version"},
		serverCheck:    []string{"pgrep", "-x", "mongod"},
		envVarPrefixes: []string{"MONGO_"},
	},
	"redis": {
		clientBinary:   "redis-cli",
		serverBinary:   "redis-server",
		versionArgs:    []string{"--version"},
		serverCheck:    []string{"pgrep", "-x", "redis-server"},
		envVarPrefixes: []string{"REDIS_"},
	},
	"cassandra": {
		clientBinary:   "cqlsh",
		serverBinary:   "cassandra",
		versionArgs:    []string{"--version"},
		serverCheck:    []string{"pgrep", "-f", "cassandra"},
		envVarPrefixes: []string{"CASSANDRA_"},
	},
	"oracle": {
		clientBinary:   "sqlplus",
		versionArgs:    []string{"-version"},
		envVarPrefixes: []string{"ORACLE_", "TNS_"},
	},
	"sqlserver": {
		clientBinary:   "sqlcmd",
		versionArgs:    []string{"-?"},
		envVarPrefixes: []string{"MSSQL_"},
	},
}

func detectDatabase(dbName string) *DatabaseInfo {
	config, exists := databaseConfigs[dbName]
	if !exists {
		return nil
	}

	info := &DatabaseInfo{
		Name:          dbName,
		ClientBinary:  config.clientBinary,
		ServerBinary:  config.serverBinary,
		EnvVars:       make(map[string]string),
		OtherBinaries: []string{},
	}

	// Check client binary
	if clientPath, err := exec.LookPath(config.clientBinary); err == nil {
		info.ClientBinary = clientPath
		// Get version
		if len(config.versionArgs) > 0 {
			cmd := exec.Command(config.clientBinary, config.versionArgs...)
			if output, err := cmd.CombinedOutput(); err == nil {
				info.ClientVersion = strings.TrimSpace(string(output))
			}
		}
	} else {
		return nil // Client not installed
	}

	// Check server binary
	if config.serverBinary != "" {
		if serverPath, err := exec.LookPath(config.serverBinary); err == nil {
			info.ServerBinary = serverPath
			// Get server version (often same as client)
			if len(config.versionArgs) > 0 {
				cmd := exec.Command(config.serverBinary, config.versionArgs...)
				if output, err := cmd.CombinedOutput(); err == nil {
					info.ServerVersion = strings.TrimSpace(string(output))
				}
			}
		}

		// Check if server is running
		if len(config.serverCheck) > 0 {
			cmd := exec.Command(config.serverCheck[0], config.serverCheck[1:]...)
			if err := cmd.Run(); err == nil {
				info.IsRunning = true
			}
		}
	}

	// Find database files (only for file-based databases)
	if len(config.fileExtensions) > 0 {
		info.DatabaseFiles = findDatabaseFiles(config.fileExtensions)
	}

	// Collect environment variables
	for _, envVar := range os.Environ() {
		parts := strings.SplitN(envVar, "=", 2)
		if len(parts) == 2 {
			key := parts[0]
			value := parts[1]
			for _, prefix := range config.envVarPrefixes {
				if strings.HasPrefix(key, prefix) {
					info.EnvVars[key] = value
					break
				}
			}
		}
	}

	return info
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

	var files []string
	for _, ext := range extensions {
		files = append(files, byExtension[strings.ToLower(ext)]...)
	}
	sort.Strings(files)
	return files
}

func showDatabaseInfo(dbName string, detailed bool) {
	info := detectDatabase(dbName)
	if info == nil {
		fmt.Printf("Database '%s' not detected on this system\n", dbName)
		os.Exit(1)
	}

	printDatabaseInfo(info, detailed)
}

func showAllDatabases(detailed bool) {
	var detectedDatabases []string
	var allInfo []*DatabaseInfo

	// Detect all databases
	for dbName := range databaseConfigs {
		if info := detectDatabase(dbName); info != nil {
			detectedDatabases = append(detectedDatabases, dbName)
			allInfo = append(allInfo, info)
		}
	}

	if len(detectedDatabases) == 0 {
		fmt.Println("No databases detected")
		return
	}

	// Print summary or detailed info
	if detailed {
		for i, info := range allInfo {
			if i > 0 {
				fmt.Println()
			}
			printDatabaseInfo(info, true)
		}
		// Print summary at the end
		fmt.Printf("\nDatabases detected: %s\n", strings.Join(detectedDatabases, ", "))
	} else {
		for _, info := range allInfo {
			printDatabaseSummary(info)
		}
	}
}

func printDatabaseSummary(info *DatabaseInfo) {
	status := "installed"
	if info.IsRunning {
		status = "running"
	}

	version := info.ClientVersion
	if version == "" {
		version = "unknown"
	} else {
		// Shorten version for summary
		lines := strings.Split(version, "\n")
		if len(lines) > 0 {
			version = strings.TrimSpace(lines[0])
			// Truncate if too long
			if len(version) > 60 {
				version = version[:57] + "..."
			}
		}
	}

	fileCount := ""
	if len(info.DatabaseFiles) > 0 {
		fileCount = fmt.Sprintf(", %d .db files", len(info.DatabaseFiles))
	}

	fmt.Printf("%-12s %-10s %s%s\n", info.Name+":", status, version, fileCount)
}

func printDatabaseInfo(info *DatabaseInfo, detailed bool) {
	// Capitalize first letter (simple replacement for deprecated strings.Title)
	displayName := strings.ToUpper(info.Name[:1]) + info.Name[1:]
	fmt.Printf("%s:\n", displayName)
	fmt.Println("----------------------------------------")

	// Client information
	fmt.Printf("  Client Binary:  %s\n", info.ClientBinary)
	if info.ClientVersion != "" {
		fmt.Printf("  Client Version: %s\n", info.ClientVersion)
	}

	// Server information
	if info.ServerBinary != "" {
		fmt.Printf("  Server Binary:  %s\n", info.ServerBinary)
		if info.ServerVersion != "" && info.ServerVersion != info.ClientVersion {
			fmt.Printf("  Server Version: %s\n", info.ServerVersion)
		}
		if info.IsRunning {
			fmt.Printf("  Status:         RUNNING\n")
		} else {
			fmt.Printf("  Status:         not running\n")
		}
	}

	if detailed {
		// Database files
		if len(info.DatabaseFiles) > 0 {
			fmt.Printf("  Database Files: (%d found in ~/src)\n", len(info.DatabaseFiles))
			for _, file := range info.DatabaseFiles {
				// Convert to relative path from home
				if homeDir, err := os.UserHomeDir(); err == nil {
					relPath := strings.Replace(file, homeDir, "~", 1)
					fmt.Printf("    - %s\n", relPath)
				} else {
					fmt.Printf("    - %s\n", file)
				}
			}
		}

		// Environment variables
		if len(info.EnvVars) > 0 {
			fmt.Printf("  Environment Variables:\n")
			keys := make([]string, 0, len(info.EnvVars))
			for key := range info.EnvVars {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				fmt.Printf("    %s=%s\n", key, redact.EnvValue(key, info.EnvVars[key]))
			}
		}
	} else if len(info.DatabaseFiles) > 0 {
		fmt.Printf("  Database Files: %d found in ~/src\n", len(info.DatabaseFiles))
	}
}

// PrintDatabaseSummaryForStatus prints a one-line summary for the main status command
func PrintDatabaseSummaryForStatus() {
	var detected []string

	for dbName := range databaseConfigs {
		if info := detectDatabase(dbName); info != nil {
			// Extract version number
			version := extractDatabaseVersion(dbName, info.ClientVersion)

			var dbStr string
			if version != "" {
				versionStr := formatVersionWithUpdate(dbName, version)
				dbStr = fmt.Sprintf("%s (%s)", dbName, versionStr)
			} else {
				dbStr = dbName
			}

			if info.IsRunning {
				dbStr += " [running]"
			}

			detected = append(detected, dbStr)
		}
	}

	if len(detected) > 0 {
		fmt.Printf("Databases: %s\n", strings.Join(detected, ", "))
	}
}

// extractDatabaseVersion extracts version number from database version output
func extractDatabaseVersion(dbName, versionOutput string) string {
	output := strings.TrimSpace(versionOutput)

	switch dbName {
	case "sqlite3":
		// "3.45.1 2024-01-30 16:01:20 ..." -> "3.45.1"
		parts := strings.Fields(output)
		if len(parts) > 0 {
			return parts[0]
		}
	case "mysql", "mariadb":
		// "mysql  Ver 8.0.39 for Linux..." -> "8.0.39"
		if strings.Contains(output, "Ver ") {
			parts := strings.Split(output, "Ver ")
			if len(parts) >= 2 {
				versionPart := strings.Fields(parts[1])
				if len(versionPart) > 0 {
					return versionPart[0]
				}
			}
		}
	case "postgres":
		// "psql (PostgreSQL) 16.6" -> "16.6"
		if strings.Contains(output, "(PostgreSQL)") {
			parts := strings.Split(output, "(PostgreSQL)")
			if len(parts) >= 2 {
				version := strings.TrimSpace(parts[1])
				return strings.Trim(version, "()")
			}
		}
	case "mongodb":
		// "2.3.7" or similar
		parts := strings.Fields(output)
		for _, part := range parts {
			if strings.Contains(part, ".") && (part[0] >= '0' && part[0] <= '9') {
				return part
			}
		}
	case "redis":
		// "redis-cli 7.0.15" -> "7.0.15"
		parts := strings.Fields(output)
		if len(parts) >= 2 {
			return parts[1]
		}
	}

	return ""
}
