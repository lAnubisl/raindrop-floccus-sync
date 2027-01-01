package helpers

import (
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"raindrop-floccus-sync/internal/models"
)

// EnvironmentConfigurationHelper is the only production environment access point.
type EnvironmentConfigurationHelper struct{}

func (EnvironmentConfigurationHelper) Read() (models.Configuration, error) {
	return ReadConfiguration(os.Getenv)
}
func ReadConfiguration(get func(string) string) (models.Configuration, error) {
	c := models.Configuration{LogLevel: "Information", RequestTimeout: 30 * time.Second, WorkingDirectory: "/var/lib/raindrop-to-floccus/repository"}
	if err := readRequiredConfiguration(get, &c); err != nil {
		return c, err
	}
	if err := validateGitConfiguration(c); err != nil {
		return c, err
	}
	if err := validateAuthorEmail(c.AuthorEmail); err != nil {
		return c, err
	}
	if err := readOptionalValues(get, &c); err != nil {
		return c, err
	}
	if err := readWorkingDirectory(get, &c); err != nil {
		return c, err
	}
	if err := readTelemetryConfiguration(get, &c); err != nil {
		return c, err
	}
	return c, nil
}
func readRequiredConfiguration(get func(string) string, c *models.Configuration) error {
	variables := []struct {
		name string
		dest *string
	}{
		{"GIT_REPOSITORY_URL", &c.RepositoryURL},
		{"GIT_SSH_PRIVATE_KEY", &c.SSHPrivateKey},
		{"RAINDROP_API_TOKEN", &c.APIToken},
		{"GIT_AUTHOR_NAME", &c.AuthorName},
		{"GIT_AUTHOR_EMAIL", &c.AuthorEmail},
	}
	for _, variable := range variables {
		value := get(variable.name)
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("required environment variable %s is missing", variable.name)
		}
		if variable.name != "GIT_SSH_PRIVATE_KEY" {
			value = strings.TrimSpace(value)
			if strings.ContainsAny(value, "\r\n") {
				return fmt.Errorf("%s must be single-line", variable.name)
			}
		}
		*variable.dest = value
	}
	return nil
}
func validateGitConfiguration(c models.Configuration) error {
	parsed, err := url.Parse(c.RepositoryURL)
	sshURI := err == nil && parsed.Scheme == "ssh" && parsed.Hostname() != "" && strings.Trim(parsed.Path, "/") != "" && parsed.RawQuery == "" && parsed.Fragment == ""
	if !sshURI && !regexp.MustCompile(`^[^@\s]+@[^:\s]+:.+$`).MatchString(c.RepositoryURL) {
		return fmt.Errorf("GIT_REPOSITORY_URL must be an SSH Git URL")
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(c.SSHPrivateKey, "\r\n", "\n")), "\n")
	if len(lines) < 3 || !regexp.MustCompile(`^-----BEGIN (OPENSSH |RSA |EC |DSA )?PRIVATE KEY-----$`).MatchString(lines[0]) || strings.Replace(lines[0], "BEGIN", "END", 1) != lines[len(lines)-1] {
		return fmt.Errorf("GIT_SSH_PRIVATE_KEY must be a multiline PEM private key")
	}
	if !regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`).MatchString(c.APIToken) {
		return fmt.Errorf("RAINDROP_API_TOKEN must be a Bearer token")
	}
	return nil
}
func validateAuthorEmail(email string) error {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return fmt.Errorf("GIT_AUTHOR_EMAIL must be an email address")
	}
	return nil
}
func readOptionalValues(get func(string) string, c *models.Configuration) error {
	if value := strings.TrimSpace(get("RAINDROP_REQUEST_TIMEOUT")); value != "" {
		timeout, err := parseTimeSpan(value)
		if err != nil || timeout <= 0 || timeout > 5*time.Minute {
			return fmt.Errorf("RAINDROP_REQUEST_TIMEOUT must be positive and at most 00:05:00")
		}
		c.RequestTimeout = timeout
	}
	if value := strings.TrimSpace(get("LOG_LEVEL")); value != "" {
		switch strings.ToLower(value) {
		case "information":
			c.LogLevel = "Information"
		case "warning":
			c.LogLevel = "Warning"
		case "error":
			c.LogLevel = "Error"
		default:
			return fmt.Errorf("LOG_LEVEL must be Information, Warning or Error")
		}
	}
	return nil
}
func readTelemetryConfiguration(get func(string) string, c *models.Configuration) error {
	c.OTLPLogsEndpoint = strings.TrimSpace(get("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"))
	if err := validateOTLPLogsEndpoint(c.OTLPLogsEndpoint); err != nil {
		return err
	}
	c.TelemetryServiceName = strings.TrimSpace(get("OTEL_SERVICE_NAME"))
	if c.TelemetryServiceName == "" {
		c.TelemetryServiceName = "raindrop-to-floccus"
	}
	c.TelemetryServiceVersion = strings.TrimSpace(get("SERVICE_VERSION"))
	if c.TelemetryServiceVersion == "" {
		c.TelemetryServiceVersion = "development"
	}
	return nil
}
func validateOTLPLogsEndpoint(value string) error {
	if value == "" {
		return nil
	}
	endpoint, err := url.Parse(value)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return fmt.Errorf("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	return nil
}
func readWorkingDirectory(get func(string) string, c *models.Configuration) error {
	if value := strings.TrimSpace(get("GIT_WORKING_DIRECTORY")); value != "" {
		c.WorkingDirectory = value
	} else if os.PathSeparator == '\\' {
		directory, err := createSecureWorkingDirectory()
		if err != nil {
			return fmt.Errorf("GIT_WORKING_DIRECTORY could not be created securely")
		}
		c.WorkingDirectory = directory
	}
	absolute, err := filepath.Abs(c.WorkingDirectory)
	if err != nil || filepath.Dir(absolute) == absolute || strings.ContainsAny(absolute, "\r\n") {
		return fmt.Errorf("GIT_WORKING_DIRECTORY must be a non-root directory")
	}
	c.WorkingDirectory = absolute
	if stat, err := os.Stat(c.WorkingDirectory); err == nil && !stat.IsDir() {
		return fmt.Errorf("GIT_WORKING_DIRECTORY points to a file")
	}
	return nil
}
func createSecureWorkingDirectory() (string, error) {
	return os.MkdirTemp("", "raindrop-to-floccus-*")
}
func parseTimeSpan(v string) (time.Duration, error) {
	if d, err := time.ParseDuration(v); err == nil {
		return d, nil
	}
	match := regexp.MustCompile(`^(?:(\d+)\.)?(\d{1,2}):(\d{2}):(\d{2})(\.\d{1,7})?$`).FindStringSubmatch(v)
	if match == nil {
		return 0, fmt.Errorf("invalid duration")
	}
	days, _ := strconv.Atoi(match[1])
	hours, _ := strconv.Atoi(match[2])
	minutes, _ := strconv.Atoi(match[3])
	seconds, _ := strconv.ParseFloat(match[4]+match[5], 64)
	if days > 24 || hours > 23 || minutes > 59 || seconds >= 60 {
		return 0, fmt.Errorf("duration out of range")
	}
	return time.Duration(days)*24*time.Hour + time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute + time.Duration(seconds*float64(time.Second)), nil
}
