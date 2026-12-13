package database

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DetectedConnection is a connection found in a project's files.
type DetectedConnection struct {
	ParsedConnection
	Source string `json:"source"` // e.g. ".env:3 DATABASE_URL"
	// Exists is true when a saved connection already points at the same database.
	Exists bool `json:"exists"`
}

var projectEnvFiles = []string{
	".env", ".env.local", ".env.development", ".env.development.local", ".env.dev", ".env.test",
	"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml",
	"docker-compose.override.yml",
}

var (
	urlInTextRe = regexp.MustCompile(`(?i)\b(?:jdbc:)?(?:postgres(?:ql)?|mysql|mariadb)://[^\s"'<>]+`)
	envLineRe   = regexp.MustCompile(`^\s*(?:-\s*)?(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*[=:]\s*(.*)$`)
	portMapRe   = regexp.MustCompile(`["']?(?:[\d.]+:)?(\d+):(\d+)["']?`)
)

// DetectProjectConnections looks for database settings in a project's .env and Docker
// Compose files: connection URLs (DATABASE_URL and friends) and DB_*, PG*, POSTGRES_* or
// MYSQL_* variable groups.
func (s *Service) DetectProjectConnections(root string) ([]DetectedConnection, error) {
	if strings.TrimSpace(root) == "" {
		return []DetectedConnection{}, nil
	}
	found := detectInProject(root)
	s.store.mu.Lock()
	conns, err := s.store.load()
	s.store.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for i := range found {
		for _, c := range conns {
			if sameTarget(c, found[i].Connection) {
				found[i].Exists = true
			}
		}
	}
	return found, nil
}

func sameTarget(a, b Connection) bool {
	if a.Driver != b.Driver {
		return false
	}
	if a.Driver == "sqlite" {
		return a.File == b.File
	}
	return strings.EqualFold(a.Host, b.Host) && a.Port == b.Port && a.User == b.User && a.Database == b.Database
}

func detectInProject(root string) []DetectedConnection {
	out := []DetectedConnection{}
	seen := map[string]bool{}
	add := func(d DetectedConnection) {
		if normalize(&d.Connection) != nil {
			return
		}
		key := fmt.Sprintf("%s|%s|%d|%s|%s|%s", d.Driver, d.Host, d.Port, d.User, d.Database, d.File)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, d)
	}
	for _, dir := range projectDirs(root, 2) {
		for _, name := range projectEnvFiles {
			path := filepath.Join(dir, name)
			info, err := os.Stat(path)
			if err != nil || info.IsDir() || info.Size() > 1<<20 {
				continue
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				rel = name
			}
			for _, d := range scanEnvFile(path, filepath.ToSlash(rel)) {
				add(d)
			}
		}
	}
	return out
}

// skipDirs are never searched for .env files.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "venv": true, "dist": true, "build": true, "target": true,
	"__pycache__": true, "coverage": true, "tmp": true, "out": true, "bin": true, "obj": true,
}

// projectDirs returns root and its subfolders down to depth levels, skipping hidden,
// dependency and build folders.
func projectDirs(root string, depth int) []string {
	out := []string{root}
	if depth == 0 {
		return out
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || skipDirs[name] {
			continue
		}
		if n++; n > 200 {
			break
		}
		out = append(out, projectDirs(filepath.Join(root, name), depth-1)...)
	}
	return out
}

func scanEnvFile(path, name string) []DetectedConnection {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []DetectedConnection
	vars := map[string]string{}
	firstLine := map[string]int{}
	hostPorts := map[int]int{} // container port -> published port (compose)
	isCompose := strings.Contains(filepath.Base(name), "compose")
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if isCompose {
			if m := portMapRe.FindStringSubmatch(strings.TrimPrefix(trimmed, "- ")); m != nil && strings.HasPrefix(trimmed, "-") {
				pub, _ := strconv.Atoi(m[1])
				ctr, _ := strconv.Atoi(m[2])
				hostPorts[ctr] = pub
			}
		}
		if m := urlInTextRe.FindString(line); m != "" && !strings.Contains(m, "${") {
			if p, err := parseConnectionURL(strings.TrimRight(m, `,;)`)); err == nil {
				key := ""
				if em := envLineRe.FindStringSubmatch(line); em != nil {
					key = " " + em[1]
				}
				out = append(out, DetectedConnection{ParsedConnection: *p, Source: fmt.Sprintf("%s:%d%s", name, n, key)})
			}
			continue
		}
		if m := envLineRe.FindStringSubmatch(line); m != nil {
			k := strings.ToUpper(m[1])
			v := strings.TrimSpace(m[2])
			if strings.HasPrefix(v, "#") {
				v = ""
			}
			if i := strings.Index(v, " #"); i >= 0 && !strings.HasPrefix(v, `"`) && !strings.HasPrefix(v, "'") {
				v = strings.TrimSpace(v[:i])
			}
			v = strings.Trim(v, `"'`)
			if strings.Contains(v, "${") {
				continue
			}
			if _, ok := vars[k]; !ok {
				vars[k] = v
				firstLine[k] = n
			}
		}
	}
	src := func(keys ...string) string {
		for _, k := range keys {
			if n, ok := firstLine[k]; ok {
				return fmt.Sprintf("%s:%d %s", name, n, k)
			}
		}
		return name
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v := vars[k]; v != "" {
				return v
			}
		}
		return ""
	}

	// Laravel / generic DB_* groups.
	if get("DB_HOST", "DB_DATABASE", "DB_NAME") != "" {
		drv := strings.ToLower(get("DB_CONNECTION", "DB_DRIVER", "DB_TYPE", "DB_ENGINE"))
		c := Connection{Host: get("DB_HOST"), User: get("DB_USERNAME", "DB_USER"), Database: get("DB_DATABASE", "DB_NAME")}
		switch {
		case strings.Contains(drv, "pg") || strings.Contains(drv, "postgres"):
			c.Driver = "postgres"
		case strings.Contains(drv, "mysql") || strings.Contains(drv, "maria"):
			c.Driver = "mysql"
		case strings.Contains(drv, "sqlite"):
			c.Driver = "sqlite"
			c.File = c.Database
			if c.File != "" && !filepath.IsAbs(c.File) {
				c.File = filepath.Join(filepath.Dir(path), c.File)
			}
		case get("DB_PORT") == "3306":
			c.Driver = "mysql"
		default:
			c.Driver = "postgres"
		}
		c.Port, _ = strconv.Atoi(get("DB_PORT"))
		out = append(out, DetectedConnection{ParsedConnection: ParsedConnection{Connection: c, Password: get("DB_PASSWORD", "DB_PASS")}, Source: src("DB_HOST", "DB_DATABASE", "DB_NAME")})
	}
	// libpq environment variables.
	if get("PGHOST", "PGDATABASE") != "" {
		c := Connection{Driver: "postgres", Host: get("PGHOST"), User: get("PGUSER"), Database: get("PGDATABASE")}
		c.Port, _ = strconv.Atoi(get("PGPORT"))
		out = append(out, DetectedConnection{ParsedConnection: ParsedConnection{Connection: c, Password: get("PGPASSWORD")}, Source: src("PGHOST", "PGDATABASE")})
	}
	// Official Docker images.
	if get("POSTGRES_PASSWORD", "POSTGRES_USER", "POSTGRES_DB") != "" {
		c := Connection{Driver: "postgres", Host: get("POSTGRES_HOST"), User: get("POSTGRES_USER"), Database: get("POSTGRES_DB")}
		if c.User == "" {
			c.User = "postgres"
		}
		if c.Database == "" {
			c.Database = c.User
		}
		c.Port, _ = strconv.Atoi(get("POSTGRES_PORT"))
		if c.Port == 0 && hostPorts[5432] != 0 {
			c.Port = hostPorts[5432]
		}
		out = append(out, DetectedConnection{ParsedConnection: ParsedConnection{Connection: c, Password: get("POSTGRES_PASSWORD")}, Source: src("POSTGRES_PASSWORD", "POSTGRES_USER", "POSTGRES_DB")})
	}
	if get("MYSQL_DATABASE", "MYSQL_USER", "MYSQL_ROOT_PASSWORD", "MARIADB_DATABASE") != "" {
		c := Connection{Driver: "mysql", Host: get("MYSQL_HOST"), User: get("MYSQL_USER", "MARIADB_USER"), Database: get("MYSQL_DATABASE", "MARIADB_DATABASE")}
		pw := get("MYSQL_PASSWORD", "MARIADB_PASSWORD")
		if c.User == "" {
			c.User, pw = "root", get("MYSQL_ROOT_PASSWORD", "MARIADB_ROOT_PASSWORD")
		}
		c.Port, _ = strconv.Atoi(get("MYSQL_PORT"))
		if c.Port == 0 && hostPorts[3306] != 0 {
			c.Port = hostPorts[3306]
		}
		out = append(out, DetectedConnection{ParsedConnection: ParsedConnection{Connection: c, Password: pw}, Source: src("MYSQL_DATABASE", "MYSQL_USER", "MYSQL_ROOT_PASSWORD", "MARIADB_DATABASE")})
	}
	for i := range out {
		c := &out[i].Connection
		if c.Name == "" {
			c.Name = filepath.Base(filepath.Dir(path))
			if c.Database != "" && c.Driver != "sqlite" {
				c.Name = c.Database + " (" + c.Name + ")"
			}
		}
		if c.Driver != "sqlite" && (c.Host == "" || isComposeService(c.Host)) && isCompose {
			// A Compose service name only resolves inside the Compose network: use the
			// published port on this machine instead.
			c.Host = "localhost"
			if pub := hostPorts[c.Port]; pub != 0 {
				c.Port = pub
			}
		}
		if out[i].Password == "" {
			c.PasswordMode = PasswordNone
		} else {
			c.PasswordMode = PasswordSave
		}
	}
	return out
}

// isComposeService guesses whether a host is a Compose service name (no dots, not an IP).
func isComposeService(h string) bool {
	return h != "localhost" && !strings.Contains(h, ".") && !strings.Contains(h, ":")
}
