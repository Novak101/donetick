package events

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"donetick.com/core/config"
	chModel "donetick.com/core/internal/chore/model"
	uModel "donetick.com/core/internal/user/model"
	"donetick.com/core/logging"
	"go.uber.org/zap"
)

const (
	METHOD_POST       = "POST"
	HEAD_CONTENT_TYPE = "Content-Type"
	CONTENT_TYPE_JSON = "application/json"
)

type EventType string

const (
	EventTypeUnknown      EventType = ""
	EventTypeTaskCreated  EventType = "task.created"
	EventTypeTaskReminder EventType = "task.reminder"
	// EventTypeTaskUpdated    EventType = "task.updated"
	EventTypeTaskCompleted    EventType = "task.completed"
	EventTypeSubTaskCompleted EventType = "subtask.completed"
	// EventTypeTaskReassigned EventType = "task.reassigned"
	EventTypeTaskSkipped   EventType = "task.skipped"
	EventTypeTaskCommented EventType = "task.commented"
	EventTypeTaskAssigned  EventType = "task.assigned"
	EventTypeThingChanged  EventType = "thing.changed"
)

type Event struct {
	Type      EventType   `json:"type"`
	URL       string      `json:"-"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data"`
}

type ChoreData struct {
	Chore       *chModel.Chore `json:"chore"`
	Username    string         `json:"username"`
	DisplayName string         `json:"display_name"`
	Note        string         `json:"note"`
	URL         string         `json:"url,omitempty"`
}

// AssignmentData describes who a chore was assigned to and by whom. Kept separate from
// ChoreData since an assignment has two people in it (assigner, assignee) rather than one
// actor, and a consumer (e.g. a Home Assistant automation) needs the assignee's identity to
// route the notification to the right person's phone.
type AssignmentData struct {
	Chore                 *chModel.Chore `json:"chore"`
	AssignedToUserID      int            `json:"assigned_to_user_id"`
	AssignedToUsername    string         `json:"assigned_to_username"`
	AssignedToDisplayName string         `json:"assigned_to_display_name"`
	AssignedByUsername    string         `json:"assigned_by_username"`
	AssignedByDisplayName string         `json:"assigned_by_display_name"`
	URL                   string         `json:"url,omitempty"`
}

type EventsProducer struct {
	client     *http.Client
	queue      chan Event
	logger     *zap.SugaredLogger
	publicHost string
}

func (p *EventsProducer) Start(ctx context.Context) {

	p.logger = logging.FromContext(ctx)

	go func() {
		for event := range p.queue {
			p.processEvent(event)
		}
	}()
}

func NewEventsProducer(cfg *config.Config) *EventsProducer {
	return &EventsProducer{
		client: &http.Client{
			Timeout: cfg.WebhookConfig.Timeout,
		},
		queue:      make(chan Event, cfg.WebhookConfig.QueueSize),
		publicHost: cfg.Server.PublicHost,
	}
}

// choreURL builds a deep link back to the chore's detail page on this instance, for
// consumers (e.g. a Home Assistant automation) that want to open the right task when a
// user taps the resulting notification. Empty if no public host is configured.
func (p *EventsProducer) choreURL(choreID int) string {
	if p.publicHost == "" {
		return ""
	}
	return fmt.Sprintf("%s/chores/%d", strings.TrimRight(p.publicHost, "/"), choreID)
}

func (p *EventsProducer) publishEvent(event Event) {
	select {
	case p.queue <- event:
		// Successfully added to queue
	default:
		log.Println("Webhook queue is full, dropping event")
	}
}

func (p *EventsProducer) processEvent(event Event) {
	p.logger.Debugw("Sending webhook event", "type", event.Type, "url", event.URL)

	eventJSON, err := json.Marshal(event)
	if err != nil {
		p.logger.Errorw("Failed to marshal webhook event", "error", err)
		return
	}

	// Pring the event and the url:
	p.logger.Debug("Sending event to webhook", "url", event.URL, "event", event)
	p.logger.Debug("Event: ", event)

	req, err := http.NewRequest(METHOD_POST, event.URL, bytes.NewBuffer(eventJSON))
	if err != nil {
		p.logger.Errorw("Failed to create webhook request", "error", err)
		return
	}
	req.Header.Set(HEAD_CONTENT_TYPE, CONTENT_TYPE_JSON)

	resp, err := p.client.Do(req)
	if err != nil {
		p.logger.Debugw("Failed to send webhook event", "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		p.logger.Errorw("Webhook request failed", "status", resp.StatusCode)
		return
	}
}

func (p *EventsProducer) ChoreCreated(ctx context.Context, webhookURL *string, chore *chModel.Chore, creator *uModel.User) {
	if webhookURL == nil {
		p.logger.Debug("No subscribers for circle, skipping webhook")
		return
	}

	event := Event{
		Type:      EventTypeTaskCreated,
		URL:       *webhookURL,
		Timestamp: time.Now().UTC(),
		Data: ChoreData{
			Chore:       chore,
			Username:    creator.Username,
			DisplayName: creator.DisplayName,
			URL:         p.choreURL(chore.ID),
		},
	}
	p.publishEvent(event)
}

func (p *EventsProducer) ChoreCompleted(ctx context.Context, webhookURL *string, chore *chModel.Chore, performer *uModel.User) {
	if webhookURL == nil {
		p.logger.Debug("No subscribers for circle, skipping webhook")
		return
	}

	event := Event{
		Type:      EventTypeTaskCompleted,
		URL:       *webhookURL,
		Timestamp: time.Now().UTC(),
		Data: ChoreData{Chore: chore,
			Username:    performer.Username,
			DisplayName: performer.DisplayName,
			URL:         p.choreURL(chore.ID),
		},
	}
	p.publishEvent(event)
}

func (p *EventsProducer) ChoreSkipped(ctx context.Context, webhookURL *string, chore *chModel.Chore, performer *uModel.User) {
	if webhookURL == nil {
		p.logger.Debug("No Webhook URL for circle, skipping webhook")
		return
	}

	event := Event{
		Type:      EventTypeTaskSkipped,
		URL:       *webhookURL,
		Timestamp: time.Now().UTC(),
		Data: ChoreData{Chore: chore,
			Username:    performer.Username,
			DisplayName: performer.DisplayName,
			URL:         p.choreURL(chore.ID),
		},
	}
	p.publishEvent(event)
}

// ChoreCommented fires when someone adds a comment to a chore, independent of its
// status (see internal/comment). commentText is the comment body, carried in the same
// Note field ChoreCreated/ChoreCompleted/ChoreSkipped would use for a completion note.
func (p *EventsProducer) ChoreCommented(ctx context.Context, webhookURL *string, chore *chModel.Chore, commenter *uModel.User, commentText string) {
	if webhookURL == nil {
		p.logger.Debug("No subscribers for circle, skipping webhook")
		return
	}

	event := Event{
		Type:      EventTypeTaskCommented,
		URL:       *webhookURL,
		Timestamp: time.Now().UTC(),
		Data: ChoreData{
			Chore:       chore,
			Username:    commenter.Username,
			DisplayName: commenter.DisplayName,
			Note:        commentText,
			URL:         p.choreURL(chore.ID),
		},
	}
	p.publishEvent(event)
}

// ChoreAssigned fires when a chore is assigned to someone, whether on creation, on a full
// edit, or via the quick-reassign shortcut - any path that sets AssignedTo to a different
// user. It deliberately never fires for a self-assignment (assigner assigning to themselves),
// since that's not news to anyone.
func (p *EventsProducer) ChoreAssigned(ctx context.Context, webhookURL *string, chore *chModel.Chore, assignedToUserID int, assignedToUsername, assignedToDisplayName string, assigner *uModel.User) {
	if webhookURL == nil {
		p.logger.Debug("No subscribers for circle, skipping webhook")
		return
	}
	if assignedToUserID == assigner.ID {
		return
	}

	event := Event{
		Type:      EventTypeTaskAssigned,
		URL:       *webhookURL,
		Timestamp: time.Now().UTC(),
		Data: AssignmentData{
			Chore:                 chore,
			AssignedToUserID:      assignedToUserID,
			AssignedToUsername:    assignedToUsername,
			AssignedToDisplayName: assignedToDisplayName,
			AssignedByUsername:    assigner.Username,
			AssignedByDisplayName: assigner.DisplayName,
			URL:                   p.choreURL(chore.ID),
		},
	}
	p.publishEvent(event)
}

func (p *EventsProducer) NotificationEvent(ctx context.Context, url string, event interface{}) {
	// print the event and the url :
	p.logger.Debug("Sending notification event")

	p.publishEvent(Event{
		URL:       url,
		Type:      EventTypeTaskReminder,
		Timestamp: time.Now().UTC(),
		Data:      event,
	})
}

func (p *EventsProducer) ThingsUpdated(ctx context.Context, url *string, data interface{}) {
	if url == nil {
		p.logger.Debug("No subscribers for circle, skipping webhook")
		return
	}
	p.publishEvent(Event{
		URL:       *url,
		Type:      EventTypeThingChanged,
		Timestamp: time.Now().UTC(),
		Data:      data,
	})
}

func (p *EventsProducer) SubtaskUpdated(ctx context.Context, url *string, data interface{}) {
	if url == nil {
		p.logger.Debug("No subscribers for circle, skipping webhook")
		return
	}
	p.publishEvent(Event{
		URL:       *url,
		Type:      EventTypeSubTaskCompleted,
		Timestamp: time.Now().UTC(),
		Data:      data,
	})
}
