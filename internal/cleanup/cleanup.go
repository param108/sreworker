package cleanup

import (
	"context"
	"log"
	"time"

	"github.com/uncanny/sreworker/internal/config"
	"github.com/uncanny/sreworker/internal/db"
	"gorm.io/gorm"
)

type Cleanup struct {
	cfg *config.Config
	db  *gorm.DB
}

func New(cfg *config.Config, database *gorm.DB) *Cleanup {
	return &Cleanup{
		cfg: cfg,
		db:  database,
	}
}

func (c *Cleanup) Run(ctx context.Context) error {
	log.Println("Cleanup: Started")

	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	if err := c.cleanup(); err != nil {
		log.Printf("Cleanup: Initial cleanup error: %v", err)
	}

	for {
		select {
		case <-ctx.Done():
			log.Println("Cleanup: Shutting down")
			return nil
		case <-ticker.C:
			if err := c.cleanup(); err != nil {
				log.Printf("Cleanup: Error: %v", err)
			}
		}
	}
}

func (c *Cleanup) cleanup() error {
	cutoff := time.Now().AddDate(0, 0, -c.cfg.RetentionDays)

	result := c.db.Where("created_at < ?", cutoff).Delete(&db.Response{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		log.Printf("Cleanup: Deleted %d old responses", result.RowsAffected)
	}

	result = c.db.Where("created_at < ?", cutoff).Delete(&db.Message{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		log.Printf("Cleanup: Deleted %d old messages", result.RowsAffected)
	}

	return nil
}
