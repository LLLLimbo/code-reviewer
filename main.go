package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

func main() {
	// CLI flags to override config
	flagConfig := flag.String("config", "config.yml", "path to YAML config file")
	flagPort := flag.Int("port", 0, "server port (overrides config)")
	flagGitHost := flag.String("git-host", "", "git host/base URL to associate with --git-token (e.g., http://gitlab.local:32303)")
	flagGitToken := flag.String("git-token", "", "git personal access token for --git-host")
	flagDefaultGitToken := flag.String("default-git-token", "", "fallback git token when no host match is found")
	flag.Parse()

	// Load configuration
	cfg, err := loadConfig(strings.TrimSpace(*flagConfig))
	if err != nil {
		log.Printf("warning: failed to load %s: %v, defaulting to port 8080", *flagConfig, err)
		cfg.Server.Port = 8080
	}
	// Apply CLI overrides
	if *flagPort > 0 {
		cfg.Server.Port = *flagPort
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	// Merge CLI git host/token if provided
	if strings.TrimSpace(*flagGitHost) != "" && strings.TrimSpace(*flagGitToken) != "" {
		// If host exists in cfg.Git, replace its token; otherwise append
		hostU, err := url.Parse(strings.TrimSpace(*flagGitHost))
		if err == nil {
			updated := false
			for i, g := range cfg.Git {
				u, err := url.Parse(strings.TrimSpace(g.URL))
				if err == nil && strings.EqualFold(u.Host, hostU.Host) {
					cfg.Git[i].AccessToken = strings.TrimSpace(*flagGitToken)
					updated = true
					break
				}
			}
			if !updated {
				cfg.Git = append(cfg.Git, struct {
					URL         string `yaml:"url"`
					AccessToken string `yaml:"access_token"`
				}{URL: strings.TrimSpace(*flagGitHost), AccessToken: strings.TrimSpace(*flagGitToken)})
			}
		}
	}

	// Use release mode by default
	if ginMode := os.Getenv("GIN_MODE"); ginMode == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery())

	// Pass default token via closure
	defaultGitToken := strings.TrimSpace(*flagDefaultGitToken)

	// Simple health check
	r.GET("/health", func(c *gin.Context) {
		c.String(http.StatusOK, "OK")
	})

	// GitLab webhook endpoint using strategy pattern for different event kinds
	r.POST("/gitlab/webhook", func(c *gin.Context) {
		// Read full body and capture headers first
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			log.Printf("failed to read request body: %v", err)
			// Acknowledge immediately without exposing error to client per async design
			c.Status(http.StatusOK)
			return
		}

		// Capture headers needed for logging/processing
		eventHeader := c.GetHeader("X-Gitlab-Event")
		eventID := c.GetHeader("X-Gitlab-Event-UUID")

		// Immediately acknowledge to GitLab to avoid timeouts and keep it asynchronous
		c.Status(http.StatusOK)

		// Process asynchronously
		go func(body []byte, eventHeader, eventID string) {
			log.Println("==== Received GitLab Webhook ====")
			if eventHeader != "" {
				log.Printf("Event: %s", eventHeader)
			}
			if eventID != "" {
				log.Printf("Event ID: %s", eventID)
			}
			log.Printf("Payload: %s", string(body))
			log.Println("=================================")

			// Build strategies
			strategies := []WebhookStrategy{
				PushStrategy{},
				MergeRequestStrategy{},
				NoteStrategy{},
			}
			var handled bool
			for _, s := range strategies {
				if s.CanHandle(eventHeader, body) {
					handled = true
					// Run
					s.Process(body, cfg, defaultGitToken, getRunner(cfg))
					break
				}
			}
			if !handled {
				log.Printf("ignored webhook: unsupported event (header=%q)", eventHeader)
			}
		}(body, eventHeader, eventID)
	})

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	log.Printf("Starting server on %s ...", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
