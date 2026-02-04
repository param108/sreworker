package worker

import (
	"context"
	"encoding/json"
	"log"
	"regexp"
	"time"

	"github.com/uncanny/sreworker/internal/claude"
	"github.com/uncanny/sreworker/internal/config"
	"github.com/uncanny/sreworker/internal/db"
	"github.com/uncanny/sreworker/internal/zulip"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Worker struct {
	cfg          *config.Config
	db           *gorm.DB
	zulipClient  *zulip.Client
	claudeClient *claude.Client
}

func New(cfg *config.Config, database *gorm.DB, zulipClient *zulip.Client, claudeClient *claude.Client) *Worker {
	return &Worker{
		cfg:          cfg,
		db:           database,
		zulipClient:  zulipClient,
		claudeClient: claudeClient,
	}
}

func (w *Worker) Run(ctx context.Context) error {
	log.Println("Worker: Started")

	for {
		select {
		case <-ctx.Done():
			log.Println("Worker: Shutting down")
			return nil
		default:
			if err := w.processMessages(ctx); err != nil {
				log.Printf("Worker: Error processing messages: %v", err)
			}

			select {
			case <-ctx.Done():
				return nil
			case <-time.After(w.cfg.WorkerPollInterval):
			}
		}
	}
}

func (w *Worker) processMessages(ctx context.Context) error {
	var messages []db.Message

	err := w.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("processed = ?", false).
			Order("created_at ASC").
			Limit(10).
			Find(&messages)
		return result.Error
	})

	if err != nil {
		return err
	}

	for _, msg := range messages {
		if err := w.processMessage(ctx, &msg); err != nil {
			log.Printf("Worker: Failed to process message %s: %v", msg.ID, err)
		}

		if err := w.db.Model(&msg).Update("processed", true).Error; err != nil {
			log.Printf("Worker: Failed to mark message %s as processed: %v", msg.ID, err)
		}
	}

	return nil
}

func (w *Worker) processMessage(ctx context.Context, msg *db.Message) error {
	var zulipMsg zulip.ZulipMessage
	if err := json.Unmarshal(msg.Details, &zulipMsg); err != nil {
		return err
	}

	var patterns []db.Pattern
	if err := w.db.Where("enabled = ?", true).Order("priority ASC").Find(&patterns).Error; err != nil {
		return err
	}

	for _, pattern := range patterns {
		matched, err := regexp.MatchString(pattern.Regex, zulipMsg.Content)
		if err != nil {
			log.Printf("Worker: Invalid regex in pattern %d: %v", pattern.ID, err)
			continue
		}

		if !matched {
			continue
		}

		log.Printf("Worker: Message %s matched pattern %d (%s)", msg.ID, pattern.ID, pattern.Name)

		response, err := w.executeClaudeAndRespond(ctx, msg, &pattern, &zulipMsg)
		if err != nil {
			log.Printf("Worker: Failed to execute Claude for message %s: %v", msg.ID, err)
			return err
		}

		log.Printf("Worker: Successfully processed message %s, response ID: %d", msg.ID, response.ID)
		return nil
	}

	return nil
}

func (w *Worker) executeClaudeAndRespond(ctx context.Context, msg *db.Message, pattern *db.Pattern, zulipMsg *zulip.ZulipMessage) (*db.Response, error) {
	claudeResponse, err := w.claudeClient.Execute(ctx, pattern.SystemPrompt, zulipMsg.Content, pattern.MCPServers)
	if err != nil {
		return nil, err
	}

	var zulipResponseID int64
	if msg.ChannelName == "dm" {
		// Reply to direct message
		zulipResponseID, err = w.zulipClient.SendDirectMessage(zulipMsg.SenderID, claudeResponse)
		if err != nil {
			log.Printf("Worker: Failed to send DM response: %v", err)
		}
	} else if msg.ChannelName != "" && zulipMsg.Subject != "" {
		// Reply to stream message
		zulipResponseID, err = w.zulipClient.SendMessage(msg.ChannelName, zulipMsg.Subject, claudeResponse)
		if err != nil {
			log.Printf("Worker: Failed to send Zulip response: %v", err)
		}
	}

	response := &db.Response{
		MessageID:       msg.ID,
		PatternID:       pattern.ID,
		Prompt:          zulipMsg.Content,
		Response:        claudeResponse,
		ZulipResponseID: zulipResponseID,
	}

	if err := w.db.Create(response).Error; err != nil {
		return nil, err
	}

	return response, nil
}
