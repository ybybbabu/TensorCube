package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/applog"
	"voice-agent-system/internal/bootstrap"
	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/config"
)

// runInteractive is the embedded terminal session: the host runs in-process
// with no server and no network transport, sharing the same SQLite the
// serve role uses, so terminal and UI histories interleave seamlessly.
func runInteractive(args []string) error {
	return runEmbeddedSession(args, true)
}

// runExec runs one prompt non-interactively and prints the final answer.
func runExec(args []string) error {
	flags := flag.NewFlagSet("exec", flag.ContinueOnError)
	configPath := flags.String("config", config.DefaultFile(), "configuration file")
	owner := flags.String("owner", "", "owner id for the exec session")
	prompt := flags.String("prompt", "", "prompt text; remaining args join when omitted")
	if err := flags.Parse(args); err != nil {
		return err
	}
	text := strings.TrimSpace(*prompt)
	if text == "" {
		text = strings.TrimSpace(strings.Join(flags.Args(), " "))
	}
	if text == "" {
		return fmt.Errorf("exec requires a prompt (--prompt or trailing args)")
	}
	return runEmbeddedSession([]string{"--config", *configPath, "--owner", *owner, "--exec", text}, false)
}

// runEmbeddedSession drives the host-backed agent service from stdin. When
// interactive is false it exits after the first prompt.
func runEmbeddedSession(args []string, interactive bool) error {
	flags := flag.NewFlagSet("chat", flag.ContinueOnError)
	configPath := flags.String("config", config.DefaultFile(), "configuration file")
	owner := flags.String("owner", "", "owner id for the session")
	systemPrompt := flags.String("system-prompt", "", "override session system prompt")
	execPrompt := flags.String("exec", "", "run one prompt and exit")
	if err := flags.Parse(args); err != nil {
		return err
	}

	closeLog, err := applog.Setup("cube-chat")
	if err != nil {
		return err
	}
	defer closeLog()

	cfg, err := config.LoadFile(*configPath)
	if err != nil {
		return err
	}
	application, err := bootstrap.NewApplication(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := application.Close(); closeErr != nil {
			fmt.Printf("cube: close application: %v\n", closeErr)
		}
	}()

	ctx := context.Background()
	service := application.App.AgentRuntime
	prompt := strOr(*systemPrompt, "You are a helpful AI agent.")
	resolvedOwner := strOr(*owner, cfg.Auth.DefaultUserID, "local")
	sessionID, err := service.NewSession(ctx, agent.SessionSpec{
		OwnerID:      resolvedOwner,
		WorkingDir:   workingDirectory(),
		SystemPrompt: prompt,
	})
	if err != nil {
		return err
	}

	printBanner := func() {
		fmt.Printf("%s session %s (embedded host; /exit to quit).\n", branding.Name(), sessionID)
	}
	answer := func(text string) error {
		var output strings.Builder
		if err := service.Prompt(ctx, sessionID, text, func(event agent.Event) error {
			if event.Delta != "" {
				output.WriteString(event.Delta)
			}
			return nil
		}); err != nil {
			return err
		}
		if output.Len() > 0 {
			fmt.Println(output.String())
		}
		return nil
	}

	if oneShot := strings.TrimSpace(*execPrompt); oneShot != "" {
		return answer(oneShot)
	}

	printBanner()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "/exit" || line == "/quit" {
			return nil
		}
		if err := answer(line); err != nil {
			fmt.Printf("error: %v\n", err)
		}
	}
	if err := scanner.Err(); err != nil && err != io.EOF {
		return err
	}
	return nil
}

func workingDirectory() string {
	value, err := os.Getwd()
	if err != nil {
		return "."
	}
	return value
}
