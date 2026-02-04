package zulip

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	site     string
	email    string
	apiKey   string
	client   *http.Client
	queueID  string
	lastEventID int64
}

type ZulipMessage struct {
	ID          int64  `json:"id"`
	SenderID    int64  `json:"sender_id"`
	Content     string `json:"content"`
	StreamID    int64  `json:"stream_id"`
	DisplayRecipient interface{} `json:"display_recipient"`
	Subject     string `json:"subject"`
	Type        string `json:"type"`
}

type Event struct {
	Type    string       `json:"type"`
	ID      int64        `json:"id"`
	Message *ZulipMessage `json:"message,omitempty"`
}

type RegisterResponse struct {
	QueueID     string `json:"queue_id"`
	LastEventID int64  `json:"last_event_id"`
	Result      string `json:"result"`
	Msg         string `json:"msg"`
}

type EventsResponse struct {
	Events []Event `json:"events"`
	Result string  `json:"result"`
	Msg    string  `json:"msg"`
}

type SendMessageResponse struct {
	ID     int64  `json:"id"`
	Result string `json:"result"`
	Msg    string `json:"msg"`
}

func NewClient(site, email, apiKey string) *Client {
	return &Client{
		site:   strings.TrimSuffix(site, "/"),
		email:  email,
		apiKey: apiKey,
		client: &http.Client{
			Timeout: 90 * time.Second,
		},
		lastEventID: -1,
	}
}

func (c *Client) doRequest(method, endpoint string, data url.Values) ([]byte, error) {
	var body io.Reader
	if data != nil {
		body = strings.NewReader(data.Encode())
	}

	req, err := http.NewRequest(method, c.site+"/api/v1"+endpoint, body)
	if err != nil {
		return nil, err
	}

	req.SetBasicAuth(c.email, c.apiKey)
	if data != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody))
	}

	return respBody, nil
}

func (c *Client) RegisterEventQueue(streams []string, listenDM bool) error {
	data := url.Values{}
	data.Set("event_types", `["message"]`)

	// Build narrow based on what we're listening to
	if listenDM && len(streams) == 0 {
		// Only DMs - use is:private narrow
		narrow := [][]interface{}{{"is", "private"}}
		narrowJSON, err := json.Marshal(narrow)
		if err != nil {
			return err
		}
		data.Set("narrow", string(narrowJSON))
	} else if !listenDM && len(streams) > 0 {
		// Only streams - use stream narrow
		narrow := make([][]interface{}, 0, len(streams))
		for _, stream := range streams {
			narrow = append(narrow, []interface{}{"stream", stream})
		}
		narrowJSON, err := json.Marshal(narrow)
		if err != nil {
			return err
		}
		data.Set("narrow", string(narrowJSON))
	}
	// If both DM and streams, don't set narrow - we'll filter in receiver

	body, err := c.doRequest("POST", "/register", data)
	if err != nil {
		return err
	}

	var resp RegisterResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return err
	}

	if resp.Result != "success" {
		return fmt.Errorf("register failed: %s", resp.Msg)
	}

	c.queueID = resp.QueueID
	c.lastEventID = resp.LastEventID
	return nil
}

func (c *Client) GetEvents() ([]Event, error) {
	if c.queueID == "" {
		return nil, fmt.Errorf("event queue not registered")
	}

	data := url.Values{}
	data.Set("queue_id", c.queueID)
	data.Set("last_event_id", fmt.Sprintf("%d", c.lastEventID))

	body, err := c.doRequest("GET", "/events?"+data.Encode(), nil)
	if err != nil {
		return nil, err
	}

	var resp EventsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}

	if resp.Result != "success" {
		return nil, fmt.Errorf("get events failed: %s", resp.Msg)
	}

	if len(resp.Events) > 0 {
		c.lastEventID = resp.Events[len(resp.Events)-1].ID
	}

	return resp.Events, nil
}

func (c *Client) SendMessage(streamName, topic, content string) (int64, error) {
	data := url.Values{}
	data.Set("type", "stream")
	data.Set("to", streamName)
	data.Set("topic", topic)
	data.Set("content", content)

	body, err := c.doRequest("POST", "/messages", data)
	if err != nil {
		return 0, err
	}

	var resp SendMessageResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}

	if resp.Result != "success" {
		return 0, fmt.Errorf("send message failed: %s", resp.Msg)
	}

	return resp.ID, nil
}

func (c *Client) SendDirectMessage(userID int64, content string) (int64, error) {
	data := url.Values{}
	data.Set("type", "direct")
	data.Set("to", fmt.Sprintf("[%d]", userID))
	data.Set("content", content)

	body, err := c.doRequest("POST", "/messages", data)
	if err != nil {
		return 0, err
	}

	var resp SendMessageResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}

	if resp.Result != "success" {
		return 0, fmt.Errorf("send direct message failed: %s", resp.Msg)
	}

	return resp.ID, nil
}

func (c *Client) IsDirectMessage(msg *ZulipMessage) bool {
	return msg.Type == "private"
}

func (c *Client) GetStreamName(msg *ZulipMessage) string {
	if msg.Type != "stream" {
		return ""
	}
	if name, ok := msg.DisplayRecipient.(string); ok {
		return name
	}
	return ""
}

type GetMessagesResponse struct {
	Messages []ZulipMessage `json:"messages"`
	Result   string         `json:"result"`
	Msg      string         `json:"msg"`
}

// GetMessages fetches messages using the messages API
// narrow examples: [["is", "private"]], [["stream", "general"], ["topic", "test"]]
func (c *Client) GetMessages(narrow [][]string, anchorMessageID int64, numAfter int) ([]ZulipMessage, error) {
	data := url.Values{}

	if len(narrow) > 0 {
		narrowJSON, err := json.Marshal(narrow)
		if err != nil {
			return nil, err
		}
		data.Set("narrow", string(narrowJSON))
	}

	if anchorMessageID > 0 {
		data.Set("anchor", fmt.Sprintf("%d", anchorMessageID))
	} else {
		data.Set("anchor", "oldest")
	}

	data.Set("num_before", "0")
	data.Set("num_after", fmt.Sprintf("%d", numAfter))

	body, err := c.doRequest("GET", "/messages?"+data.Encode(), nil)
	if err != nil {
		return nil, err
	}

	var resp GetMessagesResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}

	if resp.Result != "success" {
		return nil, fmt.Errorf("get messages failed: %s", resp.Msg)
	}

	return resp.Messages, nil
}

// GetDMMessages fetches direct messages after the given anchor
func (c *Client) GetDMMessages(anchorMessageID int64, limit int) ([]ZulipMessage, error) {
	return c.GetMessages([][]string{{"is", "private"}}, anchorMessageID, limit)
}

// GetStreamMessages fetches stream messages after the given anchor
func (c *Client) GetStreamMessages(stream string, anchorMessageID int64, limit int) ([]ZulipMessage, error) {
	return c.GetMessages([][]string{{"stream", stream}}, anchorMessageID, limit)
}

// GetStreamTopicMessages fetches messages from a specific stream/topic after the given anchor
func (c *Client) GetStreamTopicMessages(stream, topic string, anchorMessageID int64, limit int) ([]ZulipMessage, error) {
	return c.GetMessages([][]string{{"stream", stream}, {"topic", topic}}, anchorMessageID, limit)
}
