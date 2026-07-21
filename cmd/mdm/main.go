package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bytecode-larper/zoho-mdm-cli/internal/config"
	"github.com/bytecode-larper/zoho-mdm-cli/internal/mdm"
)

// Set via -ldflags at release time.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

const usage = `mdm — authenticated ManageEngine MDM API client

Usage:
  mdm <method> <path> [flags]
  mdm get|post|put|patch|delete <path> [flags]
  mdm whoami
  mdm config
  mdm version
  mdm help

Auth (first match wins for file path):
  --creds PATH | MDM_CREDS_FILE | ./creds.json | ~/.config/mdm/creds.json
  Env tokens: ZOHO_ACCESS_TOKEN, ZOHO_REFRESH_TOKEN, ZOHO_CLIENT_ID, ZOHO_CLIENT_SECRET
  Creds files are forced to mode 0600; writes are atomic.

Flags:
  -c, --creds <path>          Credentials JSON path
  -d, --data <json|@file|->   Request body
  -q, --query <k=v>           Query param (repeatable)
  -H, --header                Response status/headers on stderr
  -r, --raw                   No JSON pretty-print
  -h, --help                  Help

Safety:
  complete_wipe / corporate_wipe blocked unless MDM_ALLOW_DESTRUCTIVE=1
  Absolute URLs only allowed to the configured MDM host (https)

Examples:
  mdm get /api/v1/mdm/devices -q exclude_removed=true
  mdm post /api/v1/mdm/devices/ID/actions/lock -d '{"lock_message":"IT"}'
  mdm config

Docs: https://www.manageengine.com/mobile-device-management/api/introduction/index.html
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stdout, usage)
		return 0
	}

	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(os.Stdout, usage)
		return 0
	case "version", "--version", "-v":
		fmt.Printf("mdm %s (commit %s, built %s)\n", version, commit, date)
		return 0
	}

	method, path, data, query, credsPath, printHeaders, raw, err := parseArgs(args)
	if err != nil {
		if err.Error() == "help" {
			fmt.Fprint(os.Stdout, usage)
			return 0
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}

	cfg, err := config.LoadWith(config.LoadOptions{CredsPath: credsPath})
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 1
	}

	client, err := mdm.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "client error: %v\n", err)
		return 1
	}

	switch method {
	case "WHOAMI":
		printWhoami(cfg, client)
		return 0
	case "CONFIG":
		printConfig(cfg)
		return 0
	}

	if len(query) > 0 {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		path += sep + strings.Join(query, "&")
	}

	if err := mdm.CheckDestructive(method, path); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 3
	}

	var body []byte
	if data != "" {
		body, err = readData(data)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}

	res, err := client.Do(context.Background(), method, path, body)
	if res != nil && printHeaders {
		fmt.Fprintf(os.Stderr, "HTTP %d\n", res.StatusCode)
		for k, vals := range res.Header {
			for _, v := range vals {
				fmt.Fprintf(os.Stderr, "%s: %s\n", k, v)
			}
		}
	}
	if err != nil {
		if res != nil && len(res.Body) > 0 {
			writeBody(res.Body, raw)
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	writeBody(res.Body, raw)
	return 0
}

func printWhoami(cfg *config.Config, client *mdm.Client) {
	fmt.Printf("version\t%s\n", version)
	fmt.Printf("base_url\t%s\n", client.BaseURL())
	fmt.Printf("accounts_url\t%s\n", cfg.AccountsURL)
	fmt.Printf("creds\t%s\n", cfg.CredsPath)
	if st, err := os.Stat(cfg.CredsPath); err == nil {
		fmt.Printf("creds_mode\t%04o\n", st.Mode().Perm())
	} else {
		fmt.Printf("creds_mode\t(missing)\n")
	}
	fmt.Printf("access_token\t%s\n", mdm.RedactToken(cfg.AccessToken))
	fmt.Printf("refresh_configured\t%t\n", cfg.CanRefresh())
}

func printConfig(cfg *config.Config) {
	def, _ := config.DefaultCredsPath()
	fmt.Printf("creds_path\t%s\n", cfg.CredsPath)
	fmt.Printf("default_creds_path\t%s\n", def)
	fmt.Printf("base_url\t%s\n", cfg.BaseURL)
	fmt.Printf("accounts_url\t%s\n", cfg.AccountsURL)
	fmt.Printf("has_access_token\t%t\n", strings.TrimSpace(cfg.AccessToken) != "")
	fmt.Printf("can_refresh\t%t\n", cfg.CanRefresh())
	fmt.Printf("destructive_override\t%t\n", mdm.AllowDestructive())
}

func parseArgs(args []string) (method, path, data string, query []string, credsPath string, printHeaders, raw bool, err error) {
	method = strings.ToUpper(args[0])
	rest := args[1:]

	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "WHOAMI", "CONFIG":
	default:
		if strings.HasPrefix(args[0], "/") || strings.HasPrefix(args[0], "http") {
			method = "GET"
			rest = args
		} else {
			return "", "", "", nil, "", false, false, fmt.Errorf("unknown method %q", args[0])
		}
	}

	if method == "WHOAMI" || method == "CONFIG" {
		// still allow --creds before/after
		for i := 0; i < len(rest); {
			a := rest[i]
			switch {
			case a == "-c" || a == "--creds":
				if i+1 >= len(rest) {
					return "", "", "", nil, "", false, false, fmt.Errorf("%s requires a path", a)
				}
				credsPath = rest[i+1]
				i += 2
			case strings.HasPrefix(a, "--creds="):
				credsPath = strings.TrimPrefix(a, "--creds=")
				i++
			case a == "-h" || a == "--help":
				return "", "", "", nil, "", false, false, fmt.Errorf("help")
			case strings.HasPrefix(a, "-"):
				return "", "", "", nil, "", false, false, fmt.Errorf("unknown flag %q", a)
			default:
				return "", "", "", nil, "", false, false, fmt.Errorf("unexpected argument %q", a)
			}
		}
		return method, "", "", nil, credsPath, false, false, nil
	}

	i := 0
	for i < len(rest) {
		a := rest[i]
		switch {
		case a == "-h" || a == "--help":
			return "", "", "", nil, "", false, false, fmt.Errorf("help")
		case a == "-H" || a == "--header":
			printHeaders = true
			i++
		case a == "-r" || a == "--raw":
			raw = true
			i++
		case a == "-c" || a == "--creds":
			if i+1 >= len(rest) {
				return "", "", "", nil, "", false, false, fmt.Errorf("%s requires a path", a)
			}
			credsPath = rest[i+1]
			i += 2
		case strings.HasPrefix(a, "--creds="):
			credsPath = strings.TrimPrefix(a, "--creds=")
			i++
		case a == "-d" || a == "--data":
			if i+1 >= len(rest) {
				return "", "", "", nil, "", false, false, fmt.Errorf("%s requires a value", a)
			}
			data = rest[i+1]
			i += 2
		case strings.HasPrefix(a, "-d=") || strings.HasPrefix(a, "--data="):
			data = a[strings.Index(a, "=")+1:]
			i++
		case a == "-q" || a == "--query":
			if i+1 >= len(rest) {
				return "", "", "", nil, "", false, false, fmt.Errorf("%s requires k=v", a)
			}
			q := rest[i+1]
			if !strings.Contains(q, "=") {
				return "", "", "", nil, "", false, false, fmt.Errorf("query must be k=v, got %q", q)
			}
			query = append(query, q)
			i += 2
		case strings.HasPrefix(a, "-q=") || strings.HasPrefix(a, "--query="):
			q := a[strings.Index(a, "=")+1:]
			if !strings.Contains(q, "=") {
				return "", "", "", nil, "", false, false, fmt.Errorf("query must be k=v, got %q", q)
			}
			query = append(query, q)
			i++
		case strings.HasPrefix(a, "-"):
			return "", "", "", nil, "", false, false, fmt.Errorf("unknown flag %q", a)
		default:
			if path == "" {
				path = a
				i++
			} else {
				return "", "", "", nil, "", false, false, fmt.Errorf("unexpected argument %q", a)
			}
		}
	}

	if path == "" {
		return "", "", "", nil, "", false, false, fmt.Errorf("path required")
	}
	return method, path, data, query, credsPath, printHeaders, raw, nil
}

func readData(data string) ([]byte, error) {
	switch {
	case data == "-":
		return io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
	case strings.HasPrefix(data, "@"):
		p := strings.TrimPrefix(data, "@")
		if p == "" {
			return nil, fmt.Errorf("empty @file path")
		}
		// Prevent accidental reads of huge files.
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if st.Size() > 8<<20 {
			return nil, fmt.Errorf("body file too large: %s", filepath.Base(p))
		}
		return os.ReadFile(p)
	default:
		return []byte(data), nil
	}
}

func writeBody(body []byte, raw bool) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return
	}
	out := string(body)
	if !raw {
		out = mdm.PrettyJSON(body)
	}
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	fmt.Fprint(os.Stdout, out)
}
