package cmd

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// dbTestSentinel is the fake credential the fixtures embed; it must never
// appear in rendered output.
const dbTestSentinel = "hunter2"

// dbTestURL is a connection string carrying the sentinel as its password.
const dbTestURL = "postgres://app:" + dbTestSentinel + "@db.example.test/app"

// plainVersion stands in for the update-checking version decorator.
func plainVersion(_, version string) string { return version }

func TestKnownDatabaseNames(t *testing.T) {
	names := knownDatabaseNames()
	if len(names) != len(databaseConfigs) {
		t.Fatalf("knownDatabaseNames() returned %d names, want %d", len(names), len(databaseConfigs))
	}
	if !sort.StringsAreSorted(names) {
		t.Errorf("knownDatabaseNames() = %v, want sorted so output order is stable", names)
	}
}

func TestDetectDatabaseUnknownName(t *testing.T) {
	if info := detectDatabase(t.Context(), "no-such-database"); info != nil {
		t.Errorf("detectDatabase() = %+v, want nil for an unknown database", info)
	}
}

func TestEnvVarsWithPrefixes(t *testing.T) {
	environ := []string{
		"PGHOST=db.example.test",
		"PGPASSWORD=" + dbTestSentinel,
		"POSTGRES_URL=" + dbTestURL,
		"MYSQL_HOST=other.example.test",
		"PATH=/usr/bin",
		"MALFORMED",
		"PGEMPTY=",
	}

	got := envVarsWithPrefixes(environ, []string{"PG", "POSTGRES_"})
	want := map[string]string{
		"PGHOST":       "db.example.test",
		"PGPASSWORD":   dbTestSentinel,
		"POSTGRES_URL": dbTestURL,
		"PGEMPTY":      "",
	}

	if len(got) != len(want) {
		t.Fatalf("envVarsWithPrefixes() = %v, want %v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("envVarsWithPrefixes()[%q] = %q, want %q", key, got[key], value)
		}
	}
}

// databaseVersionSamples is what each client prints for its version flag,
// and the version number that is shown for it.
var databaseVersionSamples = []struct {
	name     string
	database string
	output   string
	want     string
}{
	{
		"sqlite3 prints a date and a source hash after the version", "sqlite3",
		"3.45.1 2024-01-30 16:01:20 e876e51a0ed5c5b3126f52e532044363a014bc594cfefa87ffb5b82257cc467a (64-bit)", "3.45.1",
	},
	{
		"mysql", "mysql",
		"mysql  Ver 8.0.39 for Linux on x86_64 (MySQL Community Server - GPL)", "8.0.39",
	},
	{
		"mysql with a distribution suffix", "mysql",
		"mysql  Ver 8.0.39-0ubuntu0.24.04.2 for Linux on x86_64 ((Ubuntu))", "8.0.39-0ubuntu0.24.04.2",
	},
	{
		"mysql from Homebrew", "mysql",
		"mysql  Ver 9.0.1 for macos14.4 on arm64 (Homebrew)", "9.0.1",
	},
	{
		"mariadb: Ver is the client protocol, Distrib the release", "mariadb",
		"mariadb  Ver 15.1 Distrib 10.11.6-MariaDB, for debian-linux-gnu (x86_64) using  EditLine wrapper", "10.11.6",
	},
	{
		"mariadb 11", "mariadb",
		"mariadb from 11.4.2-MariaDB, client 15.2 for osx10.19 (arm64) using  EditLine wrapper", "11.4.2",
	},
	{"postgres", dbPostgres, "psql (PostgreSQL) 16.6", "16.6"},
	{
		"postgres with a distribution suffix", dbPostgres,
		"psql (PostgreSQL) 16.6 (Ubuntu 16.6-0ubuntu0.24.04.1)", "16.6",
	},
	{"postgres from Homebrew", dbPostgres, "psql (PostgreSQL) 17.2 (Homebrew)", "17.2"},
	{"mongodb", "mongodb", "2.3.7", "2.3.7"},
	{"redis", "redis", "redis-cli 7.0.15", "7.0.15"},
	{"cassandra", "cassandra", "cqlsh 6.1.0", "6.1.0"},
	{
		"oracle prints the release and then the exact version", "oracle",
		"\nSQL*Plus: Release 21.0.0.0.0 - Production\nVersion 21.3.0.0.0\n", "21.3.0.0.0",
	},
	{
		"sqlserver", "sqlserver",
		"Microsoft (R) SQL Server Command Line Tool\nVersion 16.0.1000.6 Linux\nCopyright (C) 2017 Microsoft Corporation.\n", "16.0.1000.6",
	},
	{"a banner without a version", "redis", "redis-cli", ""},
	{"an error instead of a version", dbPostgres, "psql: error: could not find own program executable", ""},
	{"no output", "mysql", "", ""},
}

func TestExtractDatabaseVersion_PerDatabase(t *testing.T) {
	for _, tt := range databaseVersionSamples {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractDatabaseVersion(tt.database, tt.output); got != tt.want {
				t.Errorf("extractDatabaseVersion(%s, %q) = %q, want %q", tt.database, tt.output, got, tt.want)
			}
		})
	}
}

func TestEveryDatabaseHasAVersionSample(t *testing.T) {
	sampled := map[string]bool{}
	for _, sample := range databaseVersionSamples {
		sampled[sample.database] = true
	}
	for _, name := range knownDatabaseNames() {
		if !sampled[name] {
			t.Errorf("no version sample for %s", name)
		}
	}
}

// `status db` and the "Databases:" line of `status` must show the same
// version for the same client output.
func TestDatabaseSummaryAndStatusLineShowTheSameVersion(t *testing.T) {
	verbatim := func(_, version string) string { return version }

	for _, tt := range databaseVersionSamples {
		t.Run(tt.name, func(t *testing.T) {
			info := &DatabaseInfo{Name: tt.database, ClientVersion: tt.output}

			summary := formatDatabaseSummary(info)
			statusLine := formatDatabaseStatusLine([]*DatabaseInfo{info}, verbatim)

			wantSummary := fmt.Sprintf("%-12s %-10s %s\n", tt.database+":", "installed", tt.want)
			wantStatusLine := fmt.Sprintf("Databases: %s (%s)\n", tt.database, tt.want)
			if tt.want == "" {
				wantSummary = fmt.Sprintf("%-12s %-10s %s\n", tt.database+":", "installed", "version unknown")
				wantStatusLine = fmt.Sprintf("Databases: %s\n", tt.database)
			}
			assertText(t, summary, wantSummary)
			assertText(t, statusLine, wantStatusLine)
		})
	}
}

func TestFormatDatabaseSummary(t *testing.T) {
	tests := []struct {
		name string
		info *DatabaseInfo
		want string
	}{
		{
			name: "installed file database",
			info: &DatabaseInfo{
				Name:          "sqlite3",
				ClientVersion: "3.45.1 2024-01-30 16:01:20 e876e51a0ed5c5b3126f52e532044363a014bc594cfefa87ffb5b82257cc467a",
				DatabaseFiles: []string{"a.db", "b.db"},
			},
			want: "sqlite3:     installed  3.45.1, 2 .db files\n",
		},
		{
			name: "running server",
			info: &DatabaseInfo{Name: "redis", ClientVersion: "redis-cli 7.0.15", IsRunning: true},
			want: "redis:       running    7.0.15\n",
		},
		{
			name: "mysql banner",
			info: &DatabaseInfo{Name: "mysql", ClientVersion: "mysql  Ver 8.0.39 for Linux on x86_64 (MySQL Community Server - GPL)"},
			want: "mysql:       installed  8.0.39\n",
		},
		{
			name: "no version output",
			info: &DatabaseInfo{Name: "sqlserver"},
			want: "sqlserver:   installed  version unknown\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertText(t, formatDatabaseSummary(tt.info), tt.want)
		})
	}
}

func TestFormatDatabaseInfo(t *testing.T) {
	const home = "/home/demo"

	postgres := &DatabaseInfo{
		Name:          "postgres",
		ClientBinary:  "/usr/bin/psql",
		ClientVersion: "psql (PostgreSQL) 16.6",
		ServerBinary:  "/usr/bin/postgres",
		ServerVersion: "postgres (PostgreSQL) 16.6",
		IsRunning:     true,
		EnvVars: map[string]string{
			"PGPASSWORD":   dbTestSentinel,
			"PGHOST":       "db.example.test",
			"POSTGRES_URL": dbTestURL,
		},
	}
	sqlite := &DatabaseInfo{
		Name:          "sqlite3",
		ClientBinary:  "/usr/bin/sqlite3",
		ClientVersion: "3.45.1",
		DatabaseFiles: []string{home + "/src/app/dev.db", "/srv/data/shared.sqlite"},
		EnvVars:       map[string]string{},
	}

	tests := []struct {
		name     string
		info     *DatabaseInfo
		detailed bool
		want     []string
	}{
		{
			name:     "server database, brief",
			info:     postgres,
			detailed: false,
			want: []string{
				"Postgres:",
				"----------------------------------------",
				"  Client Binary:  /usr/bin/psql",
				"  Client Version: psql (PostgreSQL) 16.6",
				"  Server Binary:  /usr/bin/postgres",
				"  Server Version: postgres (PostgreSQL) 16.6",
				"  Status:         RUNNING",
			},
		},
		{
			name:     "server database, detailed, secrets masked and keys sorted",
			info:     postgres,
			detailed: true,
			want: []string{
				"Postgres:",
				"----------------------------------------",
				"  Client Binary:  /usr/bin/psql",
				"  Client Version: psql (PostgreSQL) 16.6",
				"  Server Binary:  /usr/bin/postgres",
				"  Server Version: postgres (PostgreSQL) 16.6",
				"  Status:         RUNNING",
				"  Environment Variables:",
				"    PGHOST=db.example.test",
				"    PGPASSWORD=********",
				"    POSTGRES_URL=postgres://app:********@db.example.test/app",
			},
		},
		{
			name:     "file database, brief shows only the file count",
			info:     sqlite,
			detailed: false,
			want: []string{
				"Sqlite3:",
				"----------------------------------------",
				"  Client Binary:  /usr/bin/sqlite3",
				"  Client Version: 3.45.1",
				"  Database Files: 2 found in ~/src",
			},
		},
		{
			name:     "file database, detailed abbreviates the home directory",
			info:     sqlite,
			detailed: true,
			want: []string{
				"Sqlite3:",
				"----------------------------------------",
				"  Client Binary:  /usr/bin/sqlite3",
				"  Client Version: 3.45.1",
				"  Database Files: (2 found in ~/src)",
				"    - ~/src/app/dev.db",
				"    - /srv/data/shared.sqlite",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatDatabaseInfo(tt.info, tt.detailed, home)
			assertText(t, got, strings.Join(tt.want, "\n")+"\n")
			if strings.Contains(got, dbTestSentinel) {
				t.Error("formatDatabaseInfo() printed a password in clear text")
			}
		})
	}
}

func TestFormatDatabaseInfoServerVariants(t *testing.T) {
	t.Run("identical server version is not repeated", func(t *testing.T) {
		got := formatDatabaseInfo(&DatabaseInfo{
			Name:          "mysql",
			ClientBinary:  "/usr/bin/mysql",
			ClientVersion: "mysql  Ver 8.0.39",
			ServerBinary:  "/usr/sbin/mysqld",
			ServerVersion: "mysql  Ver 8.0.39",
		}, false, "")
		want := "Mysql:\n----------------------------------------\n" +
			"  Client Binary:  /usr/bin/mysql\n" +
			"  Client Version: mysql  Ver 8.0.39\n" +
			"  Server Binary:  /usr/sbin/mysqld\n" +
			"  Status:         not running\n"
		assertText(t, got, want)
	})

	t.Run("unknown home directory leaves paths untouched", func(t *testing.T) {
		got := formatDatabaseInfo(&DatabaseInfo{
			Name:          "sqlite3",
			ClientBinary:  "sqlite3",
			DatabaseFiles: []string{"/home/demo/src/app/dev.db"},
		}, true, "")
		if !strings.Contains(got, "    - /home/demo/src/app/dev.db\n") {
			t.Errorf("expected the full path to be printed, got:\n%s", got)
		}
	})
}

func TestFormatAllDatabases(t *testing.T) {
	sqlite := &DatabaseInfo{Name: "sqlite3", ClientBinary: "/usr/bin/sqlite3", ClientVersion: "3.45.1"}
	redis := &DatabaseInfo{Name: "redis", ClientBinary: "/usr/bin/redis-cli", ClientVersion: "redis-cli 7.0.15"}

	t.Run("none detected", func(t *testing.T) {
		assertText(t, formatAllDatabases(nil, false), "No databases detected\n")
		assertText(t, formatAllDatabases(nil, true), "No databases detected\n")
	})

	t.Run("summary lines", func(t *testing.T) {
		want := "redis:       installed  7.0.15\n" +
			"sqlite3:     installed  3.45.1\n"
		assertText(t, formatAllDatabases([]*DatabaseInfo{redis, sqlite}, false), want)
	})

	t.Run("detailed blocks end with a roll-up", func(t *testing.T) {
		got := formatAllDatabases([]*DatabaseInfo{redis, sqlite}, true)
		want := "Redis:\n----------------------------------------\n" +
			"  Client Binary:  /usr/bin/redis-cli\n" +
			"  Client Version: redis-cli 7.0.15\n" +
			"\n" +
			"Sqlite3:\n----------------------------------------\n" +
			"  Client Binary:  /usr/bin/sqlite3\n" +
			"  Client Version: 3.45.1\n" +
			"\nDatabases detected: redis, sqlite3\n"
		assertText(t, got, want)
	})
}

func TestFormatDatabaseStatusLine(t *testing.T) {
	tests := []struct {
		name      string
		databases []*DatabaseInfo
		want      string
	}{
		{"nothing detected prints nothing", nil, ""},
		{
			name: "versions and running markers",
			databases: []*DatabaseInfo{
				{Name: "postgres", ClientVersion: "psql (PostgreSQL) 16.6", IsRunning: true},
				{Name: "sqlite3", ClientVersion: "3.45.1 2024-01-30 16:01:20"},
				{Name: "sqlserver", ClientVersion: "usage: sqlcmd"},
			},
			want: "Databases: postgres (16.6) [running], sqlite3 (3.45.1), sqlserver\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertText(t, formatDatabaseStatusLine(tt.databases, plainVersion), tt.want)
		})
	}
}

func TestExtractDatabaseVersionEdgeCases(t *testing.T) {
	tests := []struct {
		name   string
		dbName string
		output string
		want   string
	}{
		{"mariadb without a release falls back to the mysql banner", "mariadb", "mariadb  Ver 15.1 for debian-linux-gnu", "15.1"},
		{"mysql banner without Ver falls back to the first version-like word", "mysql", "mysql from 8.0", "8.0"},
		{"psql without the marker falls back to the first version-like word", "postgres", "psql 16.6", "16.6"},
		{"mongosh skips non-version words", "mongodb", "mongosh v-next 2.3.7", "2.3.7"},
		{"redis with only one word", "redis", "redis-cli", ""},
		{"empty output", "sqlite3", "   ", ""},
		{"oracle without a Version line shows the release", "oracle", "SQL*Plus: Release 21.0.0.0.0", "21.0.0.0.0"},
		{"a word after the marker that is no version is not shown", "mysql", "mysql  Ver unknown for Linux", ""},
		{"a database without a rule of its own gets the generic one", "not-a-database", "tool 1.2.3", "1.2.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractDatabaseVersion(tt.dbName, tt.output); got != tt.want {
				t.Errorf("extractDatabaseVersion(%q, %q) = %q, want %q", tt.dbName, tt.output, got, tt.want)
			}
		})
	}
}
