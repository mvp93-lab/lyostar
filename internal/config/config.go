package config

import (
	"bufio"
	"flag"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration options for Lyostar.
type Config struct {
	Port     int
	BooksDir string
	DataDir  string
}

// loadDotEnv loads KEY=VALUE pairs from a local .env file if present,
// without overriding environment variables already set by the OS/container.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}

// Load parses command line flags and environment variables.
// Priority: Command-line flags > Environment variables > .env file > Default values.
func Load() *Config {
	loadDotEnv(".env")
	defaultPort := 8080
	if envPort := os.Getenv("PORT"); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil {
			defaultPort = p
		}
	}

	defaultBooksDir := "./books"
	if envBooks := os.Getenv("BOOKS_DIR"); envBooks != "" {
		defaultBooksDir = envBooks
	}

	defaultDataDir := "./data"
	if envData := os.Getenv("DATA_DIR"); envData != "" {
		defaultDataDir = envData
	}

	port := flag.Int("port", defaultPort, "HTTP server listening port")
	books := flag.String("books", defaultBooksDir, "Path to directory containing ebook files (read-only)")
	data := flag.String("data", defaultDataDir, "Path to directory for application data and SQLite database")

	// Parse only if not already parsed (e.g., during tests)
	if !flag.Parsed() {
		flag.Parse()
	}

	return &Config{
		Port:     *port,
		BooksDir: *books,
		DataDir:  *data,
	}
}
