package configvalidator

// DefaultAppRules returns default validation rules for the "app" configuration
// section.
//
// PHP equivalent: stubs/config-validation/laravel-*/app.php.
func DefaultAppRules() []Rule {
	return []Rule{
		Make("name").Rules(Required(), String()),
		Make("env").Rules(Required(), String()),
		Make("debug").Rules(Boolean()),
		Make("url").Rules(URL()),
		Make("asset_url").Rules(Nullable(), URL()),
		Make("timezone").Rules(Timezone()),
		Make("locale").Rules(String()),
		Make("fallback_locale").Rules(String()),
		Make("cipher").Rules(String()),
		Make("key").Rules(Required(), String()).Environments(EnvProduction),
	}
}

// DefaultCacheRules returns default validation rules for the "cache"
// configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/cache.php.
func DefaultCacheRules() []Rule {
	return []Rule{
		Make("default").Rules(Required(), String()),
		Make("prefix").Rules(Nullable(), String()),
	}
}

// DefaultDatabaseRules returns default validation rules for the "database"
// configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/database.php.
func DefaultDatabaseRules() []Rule {
	return []Rule{
		Make("default").Rules(Required(), String()),
		Make("connections").Rules(Array()),
	}
}

// DefaultMailRules returns default validation rules for the "mail"
// configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/mail.php.
func DefaultMailRules() []Rule {
	return []Rule{
		Make("default").Rules(Required(), String()),
		Make("from.address").Rules(Nullable(), Email()),
		Make("from.name").Rules(Nullable(), String()),
	}
}

// DefaultSessionRules returns default validation rules for the "session"
// configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/session.php.
func DefaultSessionRules() []Rule {
	return []Rule{
		Make("driver").Rules(Required(), String()),
		Make("lifetime").Rules(Integer(), Min(1)),
		Make("expire_on_close").Rules(Boolean()),
		Make("encrypt").Rules(Boolean()),
		Make("cookie").Rules(String()),
		Make("http_only").Rules(Boolean()),
	}
}

// DefaultLoggingRules returns default validation rules for the "logging"
// configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/logging.php.
func DefaultLoggingRules() []Rule {
	return []Rule{
		Make("default").Rules(Required(), String()),
	}
}

// DefaultQueueRules returns default validation rules for the "queue"
// configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/queue.php.
func DefaultQueueRules() []Rule {
	return []Rule{
		Make("default").Rules(Required(), String()),
	}
}

// DefaultFilesystemsRules returns default validation rules for the
// "filesystems" configuration section.
//
// PHP equivalent: stubs/config-validation/laravel-*/filesystems.php.
func DefaultFilesystemsRules() []Rule {
	return []Rule{
		Make("default").Rules(Required(), String()),
	}
}

// DefaultRulesets returns a map of all built-in default rulesets keyed by
// section name.
//
// PHP equivalent: vendor:publish --tag=config-validator-defaults-laravel-*.
func DefaultRulesets() map[string][]Rule {
	return map[string][]Rule{
		"app":         DefaultAppRules(),
		"cache":       DefaultCacheRules(),
		"database":    DefaultDatabaseRules(),
		"mail":        DefaultMailRules(),
		"session":     DefaultSessionRules(),
		"logging":     DefaultLoggingRules(),
		"queue":       DefaultQueueRules(),
		"filesystems": DefaultFilesystemsRules(),
	}
}
