package httpapi

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"start/internal/config"
	"start/internal/mailer"
	"start/internal/repository"
	"start/internal/service"

	"github.com/gin-gonic/gin"
)

func externalMailRequest(t *testing.T, fields map[string]string, attachments []mailer.Attachment) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, attachment := range attachments {
		part, err := writer.CreateFormFile("attachments", attachment.Filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(attachment.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func TestExternalMailRequiresBearerBeforeParsing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	// A nil service makes any accidental passage through authentication fail loudly.
	RegisterExternal(router, nil, config.Config{APIToken: "test-mail-token"})
	for _, test := range []struct{ name, header, query string }{
		{"missing", "", ""},
		{"wrong bearer", "Bearer wrong", ""},
		{"basic auth", "Basic dXNlcjpwYXNz", ""},
		{"query only", "", "token=test-mail-token"},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send?"+test.query, strings.NewReader("invalid multipart data"))
			req.Header.Set("Content-Type", "multipart/form-data; boundary=broken")
			if test.header != "" {
				req.Header.Set("Authorization", test.header)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
				t.Fatalf("status = %d, want Bearer challenge and 401", rec.Code)
			}
			if rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "test-mail-token") {
				t.Fatal("authentication response must not cache or expose credentials")
			}
		})
	}
}

type externalMailRecorder struct {
	messages chan mailer.Message
}

func (s externalMailRecorder) Send(_ context.Context, message mailer.Message) error {
	s.messages <- message
	return nil
}

func TestExternalMailPreservesPayloadAttachmentsAndRecipientRouting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := config.Config{APIToken: "test-mail-token", MailerEmailPrivate: "private@example.com", MailerEmailWork: "work@example.com"}
	sender := externalMailRecorder{messages: make(chan mailer.Message, 4)}
	svc := service.New(repository.NewMemoryStore(), sender, cfg)
	t.Cleanup(svc.Close)
	svc.StartMailWorker()
	router := gin.New()
	RegisterExternal(router, svc, cfg)
	for _, test := range []struct {
		name        string
		fields      map[string]string
		to          string
		subject     string
		body        string
		attachments []mailer.Attachment
	}{
		{
			name:   "explicit fields and attachments",
			fields: map[string]string{"to": "person@example.com", "subject": "Shortcut note", "body": "Hello from shortcut"},
			to:     "person@example.com", subject: "Shortcut note", body: "Hello from shortcut",
			attachments: []mailer.Attachment{{Filename: "one.txt", Data: []byte("first")}, {Filename: "two.txt", Data: []byte("second")}},
		},
		{name: "private shortcut", fields: map[string]string{"body": "Private note"}, to: "private@example.com", subject: "Private note", body: "Private note"},
		{name: "work shortcut", fields: map[string]string{"body": "w Work note"}, to: "work@example.com", subject: "Work note", body: "Work note"},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := externalMailRequest(t, test.fields, test.attachments)
			req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusAccepted || !strings.HasPrefix(rec.Body.String(), "mail sent:") || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("mail response = (%d, %q)", rec.Code, rec.Body.String())
			}
			select {
			case message := <-sender.messages:
				if message.To != test.to || message.Subject != test.subject || message.Body != test.body || len(message.Attachments) != len(test.attachments) {
					t.Fatalf("unexpected queued mail: %+v", message)
				}
				for i, attachment := range message.Attachments {
					if attachment.Filename != test.attachments[i].Filename || !bytes.Equal(attachment.Data, test.attachments[i].Data) {
						t.Fatal("attachment contents changed")
					}
				}
			case <-time.After(2 * time.Second):
				t.Fatal("accepted mail did not reach the fake mail sender")
			}
		})
	}
}

func TestExternalMailRetainsValidationAndDisabledMailerResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name   string
		fields map[string]string
		sender mailer.Sender
		status int
	}{
		{"missing body", map[string]string{"to": "person@example.com", "subject": "Subject"}, noopMailSender{}, http.StatusBadRequest},
		{"invalid recipient", map[string]string{"to": "not-an-email", "subject": "Subject", "body": "Hello"}, noopMailSender{}, http.StatusBadRequest},
		{"disabled mailer", map[string]string{"to": "person@example.com", "subject": "Subject", "body": "Hello"}, mailer.DisabledSender{}, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := config.Config{APIToken: "test-mail-token"}
			svc := service.New(repository.NewMemoryStore(), test.sender, cfg)
			t.Cleanup(svc.Close)
			router := gin.New()
			RegisterExternal(router, svc, cfg)
			req := externalMailRequest(t, test.fields, nil)
			req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, test.status, rec.Body.String())
			}
		})
	}
}
