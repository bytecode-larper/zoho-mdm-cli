package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rkj/zoho-mdm/internal/config"
	"github.com/rkj/zoho-mdm/internal/mdm"
)

const usage = `mdm — authenticated ManageEngine MDM API client

Usage:
  mdm <method> <path> [flags]
  mdm get|post|put|patch|delete <path> [flags]
  mdm whoami
  mdm help

Auth is loaded from creds.json or env (ZOHO_ACCESS_TOKEN, etc.).
Token refresh is automatic when client_id + client_secret are set.

Flags:
  -d, --data <json|@file|->   Request body (JSON string, @file, or - for stdin)
  -q, --query <k=v>           Query param (repeatable)
  -H, --header                Print response status/headers to stderr
  -r, --raw                   Print body without JSON pretty-print
  -h, --help                  Show help

Safety:
  complete_wipe and corporate_wipe (device + bulk + knox) are blocked by default.
  Override only if you mean it: MDM_ALLOW_DESTRUCTIVE=1

Examples:
  mdm get /api/v1/mdm/devices
  mdm get /api/v1/mdm/devices -q exclude_removed=true -q platform=Android
  mdm get /api/v1/mdm/devices/123456
  mdm post /api/v1/mdm/devices/123456/actions/lock -d '{"lock_message":"Return me"}'
  mdm post /api/v1/mdm/devices/123456/actions/scan -d '{}'
  mdm put  /api/v1/mdm/devices/123456 -d '{"name":"Phone-01"}'
  mdm get  /api/v1/mdm/groups

Docs: https://www.manageengine.com/mobile-device-management/api/introduction/index.html
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(os.Stdout, usage)
		return 0
	}

	method, path, data, query, printHeaders, raw, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n\n%s", err, usage)
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		return 1
	}
	client := mdm.New(cfg)

	if method == "WHOAMI" {
		fmt.Printf("base_url\t%s\n", client.BaseURL())
		fmt.Printf("creds\t%s\n", cfg.CredsPath)
		tok := cfg.AccessToken
		if len(tok) > 12 {
			tok = tok[:8] + "…" + tok[len(tok)-4:]
		}
		fmt.Printf("access_token\t%s\n", tok)
		fmt.Printf("refresh_configured\t%t\n", cfg.RefreshToken != "" && cfg.ClientID != "" && cfg.ClientSecret != "")
		return 0
	}

	if len(query) > 0 {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		path = path + sep + strings.Join(query, "&")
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

func parseArgs(args []string) (method, path, data string, query []string, printHeaders, raw bool, err error) {
	method = strings.ToUpper(args[0])
	rest := args[1:]

	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "WHOAMI":
	default:
		// allow: mdm /api/v1/... as shorthand for GET
		if strings.HasPrefix(args[0], "/") || strings.HasPrefix(args[0], "http") {
			method = "GET"
			rest = args
		} else {
			return "", "", "", nil, false, false, fmt.Errorf("unknown method %q", args[0])
		}
	}

	if method == "WHOAMI" {
		return method, "", "", nil, false, false, nil
	}

	i := 0
	for i < len(rest) {
		a := rest[i]
		switch {
		case a == "-h" || a == "--help":
			return "", "", "", nil, false, false, fmt.Errorf("help")
		case a == "-H" || a == "--header":
			printHeaders = true
			i++
		case a == "-r" || a == "--raw":
			raw = true
			i++
		case a == "-d" || a == "--data":
			if i+1 >= len(rest) {
				return "", "", "", nil, false, false, fmt.Errorf("%s requires a value", a)
			}
			data = rest[i+1]
			i += 2
		case strings.HasPrefix(a, "-d=") || strings.HasPrefix(a, "--data="):
			data = a[strings.Index(a, "=")+1:]
			i++
		case a == "-q" || a == "--query":
			if i+1 >= len(rest) {
				return "", "", "", nil, false, false, fmt.Errorf("%s requires k=v", a)
			}
			query = append(query, rest[i+1])
			i += 2
		case strings.HasPrefix(a, "-q=") || strings.HasPrefix(a, "--query="):
			query = append(query, a[strings.Index(a, "=")+1:])
			i++
		case strings.HasPrefix(a, "-"):
			return "", "", "", nil, false, false, fmt.Errorf("unknown flag %q", a)
		default:
			if path == "" {
				path = a
				i++
			} else {
				return "", "", "", nil, false, false, fmt.Errorf("unexpected argument %q", a)
			}
		}
	}

	if path == "" {
		return "", "", "", nil, false, false, fmt.Errorf("path required")
	}
	if method == "HELP" {
		return "", "", "", nil, false, false, fmt.Errorf("help")
	}
	return method, path, data, query, printHeaders, raw, nil
}

func readData(data string) ([]byte, error) {
	switch {
	case data == "-":
		return io.ReadAll(os.Stdin)
	case strings.HasPrefix(data, "@"):
		return os.ReadFile(strings.TrimPrefix(data, "@"))
	default:
		return []byte(data), nil
	}
}

func writeBody(body []byte, raw bool) {
	if len(bytesTrim(body)) == 0 {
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

func bytesTrim(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}
