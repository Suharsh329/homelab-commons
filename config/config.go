// Package config provides typed environment variable loading with struct binding.
//
// Define a struct with `env`, `default`, and `required` tags, then call Load
// to populate it from environment variables and optional .env files.
package config

import (
	"bufio"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
)

// Option configures the Load behavior.
type Option func(*options)

type options struct {
	envFiles []string
	prefix   string
}

// WithEnvFile adds a .env file to load before binding. Missing files are silently ignored.
// Values from .env files do NOT override existing environment variables.
func WithEnvFile(path string) Option {
	return func(o *options) {
		o.envFiles = append(o.envFiles, path)
	}
}

// WithPrefix sets a prefix for all env var lookups.
// For example, WithPrefix("MYAPP_") causes field tagged `env:"HOST"` to read MYAPP_HOST.
func WithPrefix(prefix string) Option {
	return func(o *options) {
		o.prefix = prefix
	}
}

// Load populates the struct pointed to by dst from environment variables.
// dst must be a pointer to a struct.
func Load(dst any, opts ...Option) error {
	var o options
	for _, opt := range opts {
		opt(&o)
	}

	// Load .env files (don't override existing env vars)
	for _, path := range o.envFiles {
		if err := loadEnvFile(path); err != nil {
			return err
		}
	}

	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return fmt.Errorf("config: dst must be a non-nil pointer to a struct")
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("config: dst must be a pointer to a struct")
	}

	t := v.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		fv := v.Field(i)

		envKey := field.Tag.Get("env")
		if envKey == "" {
			continue
		}

		lookupKey := o.prefix + envKey
		val, found := os.LookupEnv(lookupKey)

		if !found {
			if def, ok := field.Tag.Lookup("default"); ok {
				val = def
				found = true
			}
		}

		if !found {
			if field.Tag.Get("required") == "true" {
				return fmt.Errorf("config: required environment variable %s is not set", lookupKey)
			}
			continue
		}

		if err := setField(fv, val, lookupKey); err != nil {
			return err
		}
	}

	return nil
}

func setField(fv reflect.Value, val, envKey string) error {
	switch fv.Kind() {
	case reflect.String:
		fv.SetString(val)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return fmt.Errorf("config: cannot parse %s=%q as int: %w", envKey, val, err)
		}
		fv.SetInt(n)
	case reflect.Bool:
		b, err := strconv.ParseBool(val)
		if err != nil {
			return fmt.Errorf("config: cannot parse %s=%q as bool: %w", envKey, val, err)
		}
		fv.SetBool(b)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return fmt.Errorf("config: cannot parse %s=%q as float: %w", envKey, val, err)
		}
		fv.SetFloat(f)
	default:
		return fmt.Errorf("config: unsupported field type %s for %s", fv.Kind(), envKey)
	}
	return nil
}

// loadEnvFile reads a .env file and sets env vars that aren't already set.
func loadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // missing file is fine
		}
		return fmt.Errorf("config: opening env file: %w", err)
	}
	defer f.Close()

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
		val = strings.TrimSpace(val)
		// Don't override existing env vars
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, val)
		}
	}
	return scanner.Err()
}
