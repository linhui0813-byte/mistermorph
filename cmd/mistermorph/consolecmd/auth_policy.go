package consolecmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/quailyquaily/mistermorph/internal/configstore"
	"github.com/quailyquaily/mistermorph/internal/configutil"
	"github.com/quailyquaily/mistermorph/internal/secref"
	"gopkg.in/yaml.v3"
)

// authConfigUnavailableCode is the code of a login refused because the saved password cannot be read.
const authConfigUnavailableCode = "config_unavailable"

// consoleAuthPolicy is what the console goes by for its login: a password, none (the console is
// open), or unknown, which keeps it locked.
type consoleAuthPolicy struct {
	password     string
	passwordHash string
	// unavailable says why the saved password could not be read. While it is set the console takes
	// no password login and is not open either; sessions that already exist keep working.
	unavailable string
}

// Use the loaded policy unless a missing reference could have produced an
// empty or partial credential. Resolve those from the password keys alone;
// unrelated settings that failed to load must not open the console.
func resolveConsoleAuthPolicy(ctx context.Context, configPath, loadedPassword, loadedHash string, source secref.Source) consoleAuthPolicy {
	if strings.TrimSpace(loadedHash) != "" {
		return consoleAuthPolicy{password: loadedPassword, passwordHash: loadedHash}
	}
	raw, err := configstore.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			// A first run may still have an environment password.
			return consoleAuthPolicy{password: loadedPassword}
		}
		return consoleAuthPolicy{unavailable: fmt.Sprintf("the saved config cannot be read: %v", err)}
	}
	if strings.TrimSpace(loadedPassword) != "" {
		// A missing hash reference must not enable a lower-priority plaintext
		// password on restart. A partially expanded password is unsafe too.
		hash, _ := yamlScalarAtPath(raw, "console.password_hash")
		plain, _ := yamlScalarAtPath(raw, "console.password")
		ref, single := secref.ParseSingleRef(plain)
		if strings.TrimSpace(hash) == "" && (!strings.Contains(plain, "${") || (single && ref.Kind == secref.RefKindOS)) {
			return consoleAuthPolicy{password: loadedPassword}
		}
	}
	return savedConsoleAuthPolicy(ctx, raw, source, nil)
}

// Resolve just the password keys, with the same per-key overrides as the
// runtime. General expansion replaces missing references with empty strings,
// which can drop a hash or silently shorten an interpolated password.
func savedConsoleAuthPolicy(ctx context.Context, raw []byte, source secref.Source, overrides consoleRuntimeOverrides) consoleAuthPolicy {
	var doc struct {
		Console struct {
			Password     string `yaml:"password"`
			PasswordHash string `yaml:"password_hash"`
		} `yaml:"console"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return consoleAuthPolicy{unavailable: "the saved config cannot be parsed"}
	}
	if source == nil {
		source = configutil.DefaultSecretRefSource()
	}
	saved := map[string]string{"console.password": doc.Console.Password, "console.password_hash": doc.Console.PasswordHash}
	for key, value := range saved {
		if env, ok := source.LookupEnv(consoleRuntimeEnvPrefix + "_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))); ok && env != "" {
			value = env
		}
		if override, ok := overrides[key].(string); ok {
			value = override
		}
		saved[key] = strings.TrimSpace(value)
	}
	if !consolePasswordConfigured(saved["console.password"], saved["console.password_hash"]) {
		// The saved config has no password: the console is open, as configured.
		return consoleAuthPolicy{}
	}
	resolver := secref.NewResolver(source)
	policy := consoleAuthPolicy{}
	for _, key := range []string{"console.password", "console.password_hash"} {
		if saved[key] == "" {
			continue
		}
		result, err := resolver.ResolveString(ctx, saved[key], secref.Options{})
		switch {
		case err != nil:
			return consoleAuthPolicy{unavailable: fmt.Sprintf("%s cannot be read: %v", key, err)}
		case len(result.MissingEnv) > 0:
			return consoleAuthPolicy{unavailable: fmt.Sprintf("%s names an environment variable that is not set: %s", key, strings.Join(result.MissingEnv, ", "))}
		case len(result.Warnings) > 0:
			return consoleAuthPolicy{unavailable: key + " cannot be resolved"}
		case strings.TrimSpace(result.Value) == "":
			return consoleAuthPolicy{unavailable: key + " resolves to nothing"}
		}
		if key == "console.password" {
			policy.password = result.Value
		} else {
			policy.passwordHash = result.Value
		}
	}
	return policy
}
