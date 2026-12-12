package laravelconfigvalidator

import (
	"slices"
	"time"

	"go.laravel.com/config"
)

// SnapshotConfig converts a Laravel for Go [*config.Config] into a nested
// configuration map keyed by standard section names ("app", "cache",
// "database", "mail", "session", "logging", "queue", "filesystems", and
// "server").
//
// Security: the returned map holds raw configuration values solely for
// in-memory rule evaluation. Never log, serialize, or print the snapshot.
func SnapshotConfig(cfg *config.Config) map[string]any {
	if cfg == nil {
		return map[string]any{}
	}

	dbDefault := cfg.Database.Default
	if dbDefault == "" && cfg.Database.URL != "" {
		dbDefault = "default"
	}
	dbConnections := make(map[string]any, len(cfg.Database.Connections))
	for name, conn := range cfg.Database.Connections {
		dbConnections[name] = map[string]any{
			"url":             conn.URL,
			"max_connections": conn.MaxConnections,
			"write_url":       conn.WriteURL,
			"read_hosts":      slices.Clone(conn.ReadHosts),
		}
	}

	logChannels := make([]string, len(cfg.Log.Channels))
	for i, ch := range cfg.Log.Channels {
		logChannels[i] = ch.Name
	}
	logDefault := ""
	if len(logChannels) > 0 {
		logDefault = logChannels[0]
	}

	queueConnections := make(map[string]any, len(cfg.Queue.Connections))
	for name, conn := range cfg.Queue.Connections {
		queueConnections[name] = map[string]any{
			"driver":     conn.Driver,
			"connection": conn.Connection,
			"table":      conn.Table,
			"queue":      conn.Queue,
		}
	}

	fsDisks := make(map[string]any, len(cfg.Filesystems.Disks))
	for name, disk := range cfg.Filesystems.Disks {
		switch d := disk.(type) {
		case config.LocalDisk:
			fsDisks[name] = map[string]any{
				"driver": "local",
				"root":   d.Root,
				"mount":  d.Mount,
				"public": d.Public,
			}
		case config.S3Disk:
			fsDisks[name] = map[string]any{
				"driver":     "s3",
				"bucket":     d.Bucket,
				"region":     d.Region,
				"endpoint":   d.Endpoint,
				"path_style": d.PathStyle,
				"url":        d.URL,
			}
		case config.CloudDisk:
			fsDisks[name] = map[string]any{
				"driver":   "cloud",
				"bucket":   d.Bucket,
				"endpoint": d.Endpoint,
				"region":   d.Region,
				"url":      d.URL,
			}
		case config.ReadThroughDisk:
			fsDisks[name] = map[string]any{
				"driver":   "read_through",
				"primary":  d.Primary,
				"fallback": d.Fallback,
			}
		default:
			fsDisks[name] = map[string]any{"driver": "custom"}
		}
	}

	return map[string]any{
		"app": map[string]any{
			"name":              cfg.App.Name,
			"env":               string(cfg.App.Env),
			"debug":             cfg.App.Debug,
			"url":               cfg.App.URL,
			"key":               cfg.App.Key,
			"cipher":            cfg.App.Cipher.String(),
			"base_path":         cfg.App.BasePath,
			"cloud":             cfg.App.Cloud,
			"previous_keys":     slices.Clone(cfg.App.PreviousKeys),
			"signed_url_ignore": slices.Clone(cfg.App.SignedURLIgnore),
		},
		"cache": map[string]any{
			"default":          cfg.Cache.Store,
			"store":            cfg.Cache.Store,
			"prefix":           cfg.Cache.Prefix,
			"connection":       cfg.Cache.Connection,
			"table":            cfg.Cache.Table,
			"redis_connection": cfg.Cache.RedisConnection,
			"failover_stores":  slices.Clone(cfg.Cache.FailoverStores),
		},
		"database": map[string]any{
			"default":         dbDefault,
			"url":             cfg.Database.URL,
			"max_connections": cfg.Database.MaxConnections,
			"connections":     dbConnections,
		},
		"mail": map[string]any{
			"default": cfg.Mail.Mailer,
			"mailer":  cfg.Mail.Mailer,
			"from": map[string]any{
				"address": cfg.Mail.FromAddress,
				"name":    cfg.Mail.FromName,
			},
			"logo_url":         cfg.Mail.LogoURL,
			"queue_connection": cfg.Mail.QueueConnection,
			"queue":            cfg.Mail.Queue,
		},
		"session": map[string]any{
			"driver":          cfg.Session.Driver,
			"connection":      cfg.Session.Connection,
			"table":           cfg.Session.Table,
			"lifetime":        int(cfg.Session.Lifetime / time.Minute),
			"expire_on_close": cfg.Session.ExpireOnClose,
			"encrypt":         cfg.Session.Encrypt,
			"cookie":          cfg.Session.Cookie,
			"path":            cfg.Session.Path,
			"domain":          cfg.Session.Domain,
			"http_only":       cfg.Session.HTTPOnly,
		},
		"logging": map[string]any{
			"default":  logDefault,
			"format":   cfg.Log.Format,
			"days":     cfg.Log.Days,
			"channels": logChannels,
		},
		"queue": map[string]any{
			"default":     cfg.Queue.Default,
			"connections": queueConnections,
		},
		"filesystems": map[string]any{
			"default": cfg.Filesystems.Default,
			"disks":   fsDisks,
		},
		"server": map[string]any{
			"host":             cfg.Server.Host,
			"port":             cfg.Server.Port,
			"max_file_uploads": cfg.Server.MaxFileUploads,
			"max_input_vars":   cfg.Server.MaxInputVars,
			"max_connections":  cfg.Server.MaxConnections,
		},
	}
}
