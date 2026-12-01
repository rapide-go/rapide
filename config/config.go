package config

import (
	"bufio"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Option configures Load behavior.
type Option func(*loadOptions)

type loadOptions struct {
	envFile string
	lookup  func(string) (string, bool)
}

// WithEnvFile loads key=value pairs from path before resolving struct fields.
// Missing files are ignored so production can rely on real environment variables.
func WithEnvFile(path string) Option {
	return func(o *loadOptions) { o.envFile = path }
}

// WithLookup overrides environment variable lookup (useful for parallel tests).
func WithLookup(fn func(string) (string, bool)) Option {
	return func(o *loadOptions) { o.lookup = fn }
}

// LoadEnv reads a .env file and sets any unset environment variables.
// Missing files are silently ignored.
func LoadEnv(path string) error {
	pairs, err := parseEnvFile(path)
	if err != nil {
		return err
	}
	for k, v := range pairs {
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
	return nil
}

func parseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	out := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		out[key] = val
	}
	return out, scanner.Err()
}

// Env returns an environment variable or fallback if unset/empty.
func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Load populates a typed config struct T (including nested structs) from
// environment variables using `env` and `default` struct tags.
func Load[T any](opts ...Option) (T, error) {
	var cfg T
	o := loadOptions{lookup: os.LookupEnv}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	var fileEnv map[string]string
	if o.envFile != "" {
		var err error
		fileEnv, err = parseEnvFile(o.envFile)
		if err != nil {
			return cfg, fmt.Errorf("config: read %s: %w", o.envFile, err)
		}
	}

	lookup := func(key string) (string, bool) {
		if v, ok := o.lookup(key); ok && v != "" {
			return v, true
		}
		if v, ok := fileEnv[key]; ok && v != "" {
			return v, true
		}
		return "", false
	}

	v := reflect.ValueOf(&cfg).Elem()
	if v.Kind() != reflect.Struct {
		return cfg, fmt.Errorf("config: Load[T] requires a struct type, got %s", v.Kind())
	}
	if err := loadStruct(v, lookup); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func loadStruct(v reflect.Value, lookup func(string) (string, bool)) error {
	t := v.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		fv := v.Field(i)
		if !fv.CanSet() {
			continue
		}

		if fv.Kind() == reflect.Struct && fv.Type() != reflect.TypeFor[time.Time]() {
			if err := loadStruct(fv, lookup); err != nil {
				return err
			}
			continue
		}

		envKey := field.Tag.Get("env")
		defVal := field.Tag.Get("default")
		if envKey == "" && defVal == "" {
			continue
		}

		raw := defVal
		if envKey != "" {
			if val, ok := lookup(envKey); ok {
				raw = val
			}
		}
		if raw == "" {
			continue
		}

		if err := setField(fv, raw); err != nil {
			return fmt.Errorf("config: field %s (%s): %w", field.Name, envKey, err)
		}
	}
	return nil
}

func setField(fv reflect.Value, raw string) error {
	if fv.Type() == reflect.TypeFor[time.Duration]() {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return err
		}
		fv.SetInt(int64(d))
		return nil
	}

	if fv.Type() == reflect.TypeFor[[]string]() {
		parts := strings.Split(raw, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		fv.Set(reflect.ValueOf(out))
		return nil
	}

	switch fv.Kind() {
	case reflect.String:
		fv.SetString(raw)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return err
		}
		fv.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return err
		}
		fv.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return err
		}
		fv.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return err
		}
		fv.SetFloat(f)
	default:
		return fmt.Errorf("unsupported config field kind: %s", fv.Kind())
	}
	return nil
}
