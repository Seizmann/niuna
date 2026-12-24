package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Seizmann/niuna/apps/niuna-backend/internal/db"
	"github.com/Seizmann/niuna/apps/niuna-backend/internal/secretbox"
)

// maxAPIKeyBytes caps the provider API key accepted by the CLI, so a
// malformed or endless stdin cannot cause unbounded allocation.
const maxAPIKeyBytes = 8192

// runLLMModel implements the llm-model bootstrap CLI. LLM provider/model
// configuration is database-based (llm_models) for the future admin
// panel; until step 9 this CLI is how the owner inserts the first
// models. The API key is read from the NIUNA_LLM_API_KEY environment
// variable or from stdin — never from argv (visible in ps). On an
// interactive terminal stdin is read with echo disabled and Enter
// submits the key; when stdin is piped, exactly one line is read. The
// key is never echoed or logged and is stored only as AES-256-GCM
// ciphertext.
//
// Usage:
//
//	server llm-model add --tier free --label "Custom free" \
//	    --base-url https://provider.example/v1 --model model-name \
//	    [--priority 10] [--temperature 0.2] [--max-output-tokens 4096] \
//	    [--timeout-seconds 180]   # API key read from stdin/env
//	server llm-model list [--tier free]
//	server llm-model disable --id <uuid>
//	server llm-model enable --id <uuid>
//
// Requires DATABASE_URL and AUTH_ENCRYPTION_KEY in the environment.
func runLLMModel(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: server llm-model <add|list|disable|enable> [flags]")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		return 1
	}
	pool, err := db.Connect(ctx, databaseURL, 2)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect database:", err)
		return 1
	}
	defer pool.Close()

	switch args[0] {
	case "add":
		return llmModelAdd(ctx, pool, args[1:], os.Stdin)
	case "list":
		return llmModelList(ctx, pool, args[1:])
	case "disable":
		return llmModelSetEnabled(ctx, pool, args[1:], false)
	case "enable":
		return llmModelSetEnabled(ctx, pool, args[1:], true)
	default:
		fmt.Fprintf(os.Stderr, "unknown llm-model command %q (add|list|disable|enable)\n", args[0])
		return 2
	}
}

func llmModelAdd(ctx context.Context, pool *db.Pool, args []string, stdin io.Reader) int {
	flags := flag.NewFlagSet("llm-model add", flag.ContinueOnError)
	tier := flags.String("tier", "", "free or paid (required)")
	label := flags.String("label", "", "display label (required)")
	baseURL := flags.String("base-url", "", "OpenAI-compatible base URL, e.g. https://provider.example/v1 (required)")
	model := flags.String("model", "", "model name (required)")
	priority := flags.Int("priority", 100, "lower runs first within the tier")
	temperature := flags.Float64("temperature", 0.2, "sampling temperature 0-2")
	maxOutput := flags.Int("max-output-tokens", 4096, "max output tokens")
	timeoutSeconds := flags.Int("timeout-seconds", 180, "per-request timeout")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *tier != "free" && *tier != "paid" {
		fmt.Fprintln(os.Stderr, "--tier must be free or paid")
		return 2
	}
	if strings.TrimSpace(*label) == "" || strings.TrimSpace(*model) == "" {
		fmt.Fprintln(os.Stderr, "--label and --model are required")
		return 2
	}
	trimmedBase := strings.TrimRight(strings.TrimSpace(*baseURL), "/")
	u, err := url.Parse(trimmedBase)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		fmt.Fprintln(os.Stderr, "--base-url must be a valid http(s) URL")
		return 2
	}

	masterKey, err := secretbox.ParseMasterKey(os.Getenv("AUTH_ENCRYPTION_KEY"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	box, err := secretbox.NewBox(masterKey)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	apiKey := strings.TrimSpace(os.Getenv("NIUNA_LLM_API_KEY"))
	if apiKey == "" {
		var err error
		apiKey, err = readAPIKey(stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read api key:", err)
			return 1
		}
	}
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "api key is required (stdin or NIUNA_LLM_API_KEY)")
		return 2
	}
	encrypted, err := box.Encrypt(apiKey)
	if err != nil {
		fmt.Fprintln(os.Stderr, "encrypt api key:", err)
		return 1
	}

	var id string
	err = pool.QueryRow(ctx, `
		insert into public.llm_models
			(tier, label, base_url, model, api_key_encrypted, priority,
			 temperature, max_output_tokens, timeout_seconds)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		returning id`,
		*tier, strings.TrimSpace(*label), trimmedBase, strings.TrimSpace(*model),
		encrypted, *priority, *temperature, *maxOutput, *timeoutSeconds).Scan(&id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "insert llm model:", err)
		return 1
	}
	fmt.Printf("added llm model id=%s tier=%s label=%q model=%q priority=%d (api key stored encrypted)\n",
		id, *tier, strings.TrimSpace(*label), strings.TrimSpace(*model), *priority)
	return 0
}

// readAPIKey reads the provider API key from stdin. On an interactive
// terminal it prompts and reads with echo disabled, so Enter submits
// the key and the key never appears on screen. Otherwise (piped or
// redirected stdin) it reads exactly one line. The returned key is
// trimmed; an empty key is returned as "" for the caller to reject.
func readAPIKey(stdin io.Reader) (string, error) {
	if file, ok := stdin.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		fmt.Fprint(os.Stderr, "Paste the provider API key, then press Enter (input is hidden): ")
		raw, err := term.ReadPassword(int(file.Fd()))
		// ReadPassword swallows the Enter keypress; move to a fresh
		// line so later output does not run into the prompt.
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return checkAPIKeyLength(strings.TrimSpace(string(raw)))
	}
	return readAPIKeyLine(stdin)
}

// readAPIKeyLine reads a single line from r, stopping at the first
// newline or at EOF — it never waits for EOF after a newline, so an
// interactive paste followed by Enter returns immediately. Allocation
// is bounded: input longer than maxAPIKeyBytes (plus a CRLF terminator)
// is rejected.
func readAPIKeyLine(r io.Reader) (string, error) {
	reader := bufio.NewReaderSize(r, 4096)
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxAPIKeyBytes+2 { // +2 allows a trailing CRLF
			return "", fmt.Errorf("api key is too long (maximum %d bytes)", maxAPIKeyBytes)
		}
		switch {
		case err == nil:
			return checkAPIKeyLength(strings.TrimSpace(string(line)))
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			// Partial final line without a newline.
			return checkAPIKeyLength(strings.TrimSpace(string(line)))
		default:
			return "", err
		}
	}
}

func checkAPIKeyLength(key string) (string, error) {
	if len(key) > maxAPIKeyBytes {
		return "", fmt.Errorf("api key is too long (maximum %d bytes)", maxAPIKeyBytes)
	}
	return key, nil
}

func llmModelList(ctx context.Context, pool *db.Pool, args []string) int {
	flags := flag.NewFlagSet("llm-model list", flag.ContinueOnError)
	tier := flags.String("tier", "", "filter by tier (free|paid)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	query := `
		select id, tier, label, base_url, model, priority, enabled
		from public.llm_models`
	var queryArgs []any
	if *tier != "" {
		query += ` where tier = $1`
		queryArgs = append(queryArgs, *tier)
	}
	query += ` order by tier, priority, created_at`
	rows, err := pool.Query(ctx, query, queryArgs...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "list llm models:", err)
		return 1
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id, rowTier, label, baseURL, model string
		var priority int
		var enabled bool
		if err := rows.Scan(&id, &rowTier, &label, &baseURL, &model, &priority, &enabled); err != nil {
			fmt.Fprintln(os.Stderr, "scan llm model:", err)
			return 1
		}
		fmt.Printf("%s tier=%s priority=%d enabled=%v label=%q model=%q base_url=%s\n",
			id, rowTier, priority, enabled, label, model, baseURL)
		count++
	}
	if err := rows.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "list llm models:", err)
		return 1
	}
	if count == 0 {
		fmt.Println("no llm models configured")
	}
	return 0
}

func llmModelSetEnabled(ctx context.Context, pool *db.Pool, args []string, enabled bool) int {
	name := "disable"
	if enabled {
		name = "enable"
	}
	flags := flag.NewFlagSet("llm-model "+name, flag.ContinueOnError)
	id := flags.String("id", "", "llm model id (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*id) == "" {
		fmt.Fprintln(os.Stderr, "--id is required")
		return 2
	}
	tag, err := pool.Exec(ctx,
		`update public.llm_models set enabled = $2 where id = $1`,
		strings.TrimSpace(*id), enabled)
	if err != nil {
		fmt.Fprintln(os.Stderr, name+" llm model:", err)
		return 1
	}
	if tag.RowsAffected() == 0 {
		fmt.Fprintln(os.Stderr, "no llm model with that id")
		return 1
	}
	fmt.Printf("%sd llm model %s\n", name, strings.TrimSpace(*id))
	return 0
}
