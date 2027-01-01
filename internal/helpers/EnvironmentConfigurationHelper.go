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
	for _, variable := range []struct {
		name string
		dest *string
	}{
		{"GIT_REPOSITORY_URL", &c.RepositoryURL}, {"GIT_SSH_PRIVATE_KEY", &c.SSHPrivateKey}, {"RAINDROP_API_TOKEN", &c.APIToken}, {"GIT_AUTHOR_NAME", &c.AuthorName}, {"GIT_AUTHOR_EMAIL", &c.AuthorEmail},
	} {
		name, dest := variable.name, variable.dest
		v := get(name)
		if strings.TrimSpace(v) == "" {
			return c, fmt.Errorf("required environment variable %s is missing", name)
		}
		if name != "GIT_SSH_PRIVATE_KEY" {
			v = strings.TrimSpace(v)
			if strings.ContainsAny(v, "\r\n") {
				return c, fmt.Errorf("%s must be single-line", name)
			}
		}
		*dest = v
	}
	parsed, err := url.Parse(c.RepositoryURL)
	sshURI := err == nil && parsed.Scheme == "ssh" && parsed.Hostname() != "" && strings.Trim(parsed.Path, "/") != "" && parsed.RawQuery == "" && parsed.Fragment == ""
	if !sshURI && !regexp.MustCompile(`^[^@\s]+@[^:\s]+:.+$`).MatchString(c.RepositoryURL) {
		return c, fmt.Errorf("GIT_REPOSITORY_URL must be an SSH Git URL")
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(c.SSHPrivateKey, "\r\n", "\n")), "\n")
	if len(lines) < 3 || !regexp.MustCompile(`^-----BEGIN (OPENSSH |RSA |EC |DSA )?PRIVATE KEY-----$`).MatchString(lines[0]) || strings.Replace(lines[0], "BEGIN", "END", 1) != lines[len(lines)-1] {
		return c, fmt.Errorf("GIT_SSH_PRIVATE_KEY must be a multiline PEM private key")
	}
	if !regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`).MatchString(c.APIToken) {
		return c, fmt.Errorf("RAINDROP_API_TOKEN must be a Bearer token")
	}
	addr, err := mail.ParseAddress(c.AuthorEmail)
	if err != nil || addr.Address != c.AuthorEmail {
		return c, fmt.Errorf("GIT_AUTHOR_EMAIL must be an email address")
	}
	if value := strings.TrimSpace(get("RAINDROP_REQUEST_TIMEOUT")); value != "" {
		timeout, err := parseTimeSpan(value)
		if err != nil || timeout <= 0 || timeout > 5*time.Minute {
			return c, fmt.Errorf("RAINDROP_REQUEST_TIMEOUT must be positive and at most 00:05:00")
		}
		c.RequestTimeout = timeout
	}
	if v := strings.TrimSpace(get("LOG_LEVEL")); v != "" {
		switch strings.ToLower(v) {
		case "information":
			c.LogLevel = "Information"
		case "warning":
			c.LogLevel = "Warning"
		case "error":
			c.LogLevel = "Error"
		default:
			return c, fmt.Errorf("LOG_LEVEL must be Information, Warning or Error")
		}
	}
	if v := strings.TrimSpace(get("GIT_WORKING_DIRECTORY")); v != "" {
		c.WorkingDirectory = v
	} else if os.PathSeparator == '\\' {
		c.WorkingDirectory, err = createSecureWorkingDirectory()
		if err != nil {
			return c, fmt.Errorf("GIT_WORKING_DIRECTORY could not be created securely")
		}
	}
	c.WorkingDirectory, err = filepath.Abs(c.WorkingDirectory)
	if err != nil || filepath.Dir(c.WorkingDirectory) == c.WorkingDirectory || strings.ContainsAny(c.WorkingDirectory, "\r\n") {
		return c, fmt.Errorf("GIT_WORKING_DIRECTORY must be a non-root directory")
	}
	if st, err := os.Stat(c.WorkingDirectory); err == nil && !st.IsDir() {
		return c, fmt.Errorf("GIT_WORKING_DIRECTORY points to a file")
	}
	c.OTLPLogsEndpoint = strings.TrimSpace(get("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"))
	if c.OTLPLogsEndpoint != "" {
		endpoint, endpointErr := url.Parse(c.OTLPLogsEndpoint)
		if endpointErr != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return c, fmt.Errorf("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT must be an absolute HTTP(S) URL without credentials, query or fragment")
		}
	}
	c.TelemetryServiceName = strings.TrimSpace(get("OTEL_SERVICE_NAME"))
	if c.TelemetryServiceName == "" {
		c.TelemetryServiceName = "raindrop-to-floccus"
	}
	c.TelemetryServiceVersion = strings.TrimSpace(get("SERVICE_VERSION"))
	if c.TelemetryServiceVersion == "" {
		c.TelemetryServiceVersion = "development"
	}
	return c, nil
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
