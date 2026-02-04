package receiver

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/uncanny/sreworker/internal/config"
	"github.com/uncanny/sreworker/internal/db"
	"github.com/uncanny/sreworker/internal/zulip"
	"gorm.io/gorm"
)

const backfillBatchSize = 100

type Receiver struct {
	cfg    *config.Config
	db     *gorm.DB
	client *zulip.Client
}

func New(cfg *config.Config, database *gorm.DB, client *zulip.Client) *Receiver {
	return &Receiver{
		cfg:    cfg,
		db:     database,
		client: client,
	}
}

func (r *Receiver) Run(ctx context.Context) error {
	// Backfill missed messages on startup
	if err := r.backfill(); err != nil {
		log.Printf("Receiver: Backfill error: %v", err)
	}

	streams := r.cfg.GetUniqueStreams()
	if err := r.client.RegisterEventQueue(streams, r.cfg.ListenDM); err != nil {
		return err
	}
	log.Printf("Receiver: Event queue registered (DM: %v, streams: %v)", r.cfg.ListenDM, streams)

	for {
		select {
		case <-ctx.Done():
			log.Println("Receiver: Shutting down")
			return nil
		default:
			if err := r.poll(ctx); err != nil {
				log.Printf("Receiver: Poll error: %v", err)

				// Sleep with context awareness for faster shutdown
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(5 * time.Second):
				}

				if err := r.client.RegisterEventQueue(streams, r.cfg.ListenDM); err != nil {
					log.Printf("Receiver: Failed to re-register queue: %v", err)
				}
			}
		}
	}
}

func (r *Receiver) backfill() error {
	log.Println("Receiver: Starting backfill of missed messages")

	// Backfill DMs if configured
	if r.cfg.ListenDM {
		if err := r.backfillSource("dm"); err != nil {
			log.Printf("Receiver: Failed to backfill DMs: %v", err)
		}
	}

	// Backfill each filter
	for _, filter := range r.cfg.ZulipFilters {
		source := filterToSource(filter)
		if err := r.backfillSource(source); err != nil {
			log.Printf("Receiver: Failed to backfill %s: %v", source, err)
		}
	}

	log.Println("Receiver: Backfill complete")
	return nil
}

func (r *Receiver) backfillSource(source string) error {
	cursor, err := db.GetCursor(r.db, source)
	if err != nil {
		return err
	}

	// No cursor stored - skip backfill, just listen for new messages
	if cursor == 0 {
		log.Printf("Receiver: No cursor for %s, starting fresh", source)
		return nil
	}

	log.Printf("Receiver: Backfilling %s from message ID %d", source, cursor)

	for {
		var messages []zulip.ZulipMessage
		var err error

		if source == "dm" {
			messages, err = r.client.GetDMMessages(cursor, backfillBatchSize)
		} else {
			// Parse source back to stream/topic
			stream, topic := parseSource(source)
			if topic != "" {
				messages, err = r.client.GetStreamTopicMessages(stream, topic, cursor, backfillBatchSize)
			} else {
				messages, err = r.client.GetStreamMessages(stream, cursor, backfillBatchSize)
			}
		}

		if err != nil {
			return err
		}

		if len(messages) == 0 {
			break
		}

		var maxID int64
		for _, msg := range messages {
			// Skip the anchor message itself (we already have it)
			if msg.ID == cursor {
				continue
			}
			if err := r.storeMessage(&msg); err != nil {
				log.Printf("Receiver: Failed to store backfill message %d: %v", msg.ID, err)
				continue
			}
			if msg.ID > maxID {
				maxID = msg.ID
			}
		}

		if maxID > cursor {
			cursor = maxID
			if err := db.SetCursor(r.db, source, cursor); err != nil {
				log.Printf("Receiver: Failed to update cursor for %s: %v", source, err)
			}
		}

		// If we got fewer messages than requested, we've reached the end
		if len(messages) < backfillBatchSize {
			break
		}
	}

	return nil
}

func (r *Receiver) poll(ctx context.Context) error {
	events, err := r.client.GetEvents()
	if err != nil {
		return err
	}

	for _, event := range events {
		if event.Type != "message" || event.Message == nil {
			continue
		}

		if err := r.storeMessage(event.Message); err != nil {
			log.Printf("Receiver: Failed to store message %d: %v", event.Message.ID, err)
			continue
		}

		// Update cursor for this message's source
		source := r.getMessageSource(event.Message)
		if source != "" {
			if err := r.updateCursorIfNewer(source, event.Message.ID); err != nil {
				log.Printf("Receiver: Failed to update cursor: %v", err)
			}
		}
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(r.cfg.ReceiverPollInterval):
	}

	return nil
}

func (r *Receiver) storeMessage(msg *zulip.ZulipMessage) error {
	isDM := r.client.IsDirectMessage(msg)
	streamName := r.client.GetStreamName(msg)
	topic := msg.Subject

	// Filter: accept DMs if configured, or stream messages matching filters
	if isDM {
		if !r.cfg.ListenDM {
			return nil
		}
	} else {
		if !r.cfg.MatchesFilter(streamName, topic) {
			return nil
		}
	}

	details, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	channelName := streamName
	if isDM {
		channelName = "dm"
	}

	message := &db.Message{
		ZulipMessageID: msg.ID,
		ChannelName:    channelName,
		UserID:         msg.SenderID,
		Details:        details,
		Processed:      false,
	}

	result := r.db.Where("zulip_message_id = ?", msg.ID).FirstOrCreate(message)
	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected > 0 {
		if isDM {
			log.Printf("Receiver: Stored DM %d from user %d", msg.ID, msg.SenderID)
		} else {
			log.Printf("Receiver: Stored message %d from channel %s topic %s", msg.ID, streamName, topic)
		}
	}

	return nil
}

func (r *Receiver) getMessageSource(msg *zulip.ZulipMessage) string {
	if r.client.IsDirectMessage(msg) {
		if r.cfg.ListenDM {
			return "dm"
		}
		return ""
	}

	streamName := r.client.GetStreamName(msg)
	topic := msg.Subject

	// Find the matching filter to determine the source
	for _, filter := range r.cfg.ZulipFilters {
		if filter.Stream == streamName {
			if filter.Topic == "" || filter.Topic == topic {
				return filterToSource(filter)
			}
		}
	}
	return ""
}

func (r *Receiver) updateCursorIfNewer(source string, messageID int64) error {
	current, err := db.GetCursor(r.db, source)
	if err != nil {
		return err
	}
	if messageID > current {
		return db.SetCursor(r.db, source, messageID)
	}
	return nil
}

// filterToSource converts a StreamFilter to a cursor source string
func filterToSource(filter config.StreamFilter) string {
	if filter.Topic != "" {
		return filter.Stream + ":" + filter.Topic
	}
	return filter.Stream
}

// parseSource converts a cursor source string back to stream/topic
func parseSource(source string) (stream, topic string) {
	for i, c := range source {
		if c == ':' {
			return source[:i], source[i+1:]
		}
	}
	return source, ""
}
