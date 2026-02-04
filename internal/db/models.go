package db

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Message struct {
	ID             uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	ZulipMessageID int64           `gorm:"uniqueIndex;not null"`
	ChannelName    string          `gorm:"type:varchar(255)"`
	UserID         int64           `gorm:"not null"`
	Details        json.RawMessage `gorm:"type:jsonb"`
	Processed      bool            `gorm:"default:false;index"`
	CreatedAt      time.Time       `gorm:"autoCreateTime;index"`
}

// BeforeCreate generates a UUID if not set
func (m *Message) BeforeCreate(tx *gorm.DB) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	return nil
}

type Pattern struct {
	ID           int64           `gorm:"primaryKey;autoIncrement"`
	Name         string          `gorm:"type:varchar(255);not null"`
	Regex        string          `gorm:"type:varchar(1024);not null"`
	SystemPrompt string          `gorm:"type:text"`
	MCPServers   json.RawMessage `gorm:"type:jsonb"`
	Enabled      bool            `gorm:"default:true;index"`
	Priority     int             `gorm:"default:0;index"`
}

type Response struct {
	ID              int64     `gorm:"primaryKey;autoIncrement"`
	MessageID       uuid.UUID `gorm:"type:uuid;not null;index"`
	Message         Message   `gorm:"foreignKey:MessageID;constraint:OnDelete:CASCADE"`
	PatternID       int64     `gorm:"not null"`
	Pattern         Pattern   `gorm:"foreignKey:PatternID"`
	Prompt          string    `gorm:"type:text"`
	Response        string    `gorm:"type:text"`
	ZulipResponseID int64     `gorm:"default:0"`
	CreatedAt       time.Time `gorm:"autoCreateTime"`
}

// Cursor tracks the last seen message ID per source (dm, stream, or stream:topic)
type Cursor struct {
	Source        string    `gorm:"primaryKey;type:varchar(512)"` // "dm", "stream", or "stream:topic"
	LastMessageID int64     `gorm:"not null"`
	UpdatedAt     time.Time `gorm:"autoUpdateTime"`
}

func GetCursor(db *gorm.DB, source string) (int64, error) {
	var cursor Cursor
	result := db.Where("source = ?", source).First(&cursor)
	if result.Error == gorm.ErrRecordNotFound {
		return 0, nil
	}
	if result.Error != nil {
		return 0, result.Error
	}
	return cursor.LastMessageID, nil
}

func SetCursor(db *gorm.DB, source string, lastMessageID int64) error {
	cursor := Cursor{
		Source:        source,
		LastMessageID: lastMessageID,
	}
	return db.Save(&cursor).Error
}
