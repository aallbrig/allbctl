package cmd

import "testing"

func TestDatabaseServerVersion_IsTheReleaseNotTheProtocol(t *testing.T) {
	tests := []struct {
		name   string
		db     string
		banner string
		want   string
	}{
		{
			"MariaDB server banner with the protocol version first", "mariadb",
			"mariadbd  Ver 15.1 Distrib 10.11.6-MariaDB, for debian-linux-gnu (x86_64) using  EditLine wrapper", "10.11.6",
		},
		{
			"MariaDB server banner with the packager's suffix", "mariadb",
			"mariadbd  Ver 10.11.6-MariaDB-0+deb12u1 for debian-linux-gnu on x86_64 (Debian 12)", "10.11.6",
		},
		{
			"MySQL server", "mysql",
			"/usr/sbin/mysqld  Ver 8.0.39-0ubuntu0.22.04.1 for Linux on x86_64 ((Ubuntu))", "8.0.39-0ubuntu0.22.04.1",
		},
		{"PostgreSQL server", dbPostgres, "postgres (PostgreSQL) 16.6 (Ubuntu 16.6-0ubuntu0.24.04.1)", "16.6"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := databaseConfigs[tt.db]
			info := &DatabaseInfo{
				Name:          tt.db,
				ClientBinary:  "/usr/bin/" + config.clientBinary,
				ServerBinary:  "/usr/sbin/" + config.serverBinary,
				ServerVersion: tt.banner,
			}
			data := databaseData(tt.db, config, info, nil, false)
			if data.Server == nil || data.Server.Version == nil || *data.Server.Version != tt.want {
				t.Errorf("server version of %q = %v, want %q", tt.banner, data.Server, tt.want)
			}
		})
	}
}
