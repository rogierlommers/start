package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"start/internal/service"

	"github.com/dustin/go-humanize"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

const generatedSubjectMaxLen = 80

type sendMailRequest struct {
	Body      string `form:"body" binding:"required"`
	Subject   string `form:"subject"`
	To        string `form:"to"`
	Recipient string `form:"recipient"`
}

// sendMail godoc
// @Summary Send email message with optional attachments
// @Tags mail
// @Accept mpfd
// @Produce plain
// @Param body formData string true "Email body"
// @Param subject formData string false "Email subject"
// @Param to formData string false "Explicit recipient email address"
// @Param recipient formData string false "Configured destination (defaults to private when to is omitted); cannot be combined with to" Enums(private, work)
// @Param attachments formData file false "File attachments (can be multiple)"
// @Success 202 "Mail accepted for sending"
// @Failure 400 "Bad request"
// @Failure 503 "Service unavailable"
// @Router /api/mail/send [post]
func (h handlers) sendMail(c *gin.Context) {
	var req sendMailRequest
	if err := c.ShouldBind(&req); err != nil {
		c.String(http.StatusBadRequest, "invalid request: missing required fields")
		return
	}

	if req.Recipient != "" && req.To != "" {
		c.String(http.StatusBadRequest, "recipient and to cannot be combined")
		return
	}
	if req.To == "" {
		switch req.Recipient {
		case "", "private":
			req.To = h.cfg.MailerEmailPrivate
		case "work":
			req.To = h.cfg.MailerEmailWork
		default:
			c.String(http.StatusBadRequest, "recipient must be private or work")
			return
		}
		if strings.TrimSpace(req.To) == "" {
			c.String(http.StatusServiceUnavailable, "selected email destination is not configured")
			return
		}
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Subject == "" {
		req.Subject = deriveSubject(req.Body)
	}

	// if parse multipart form
	var attachments []service.SendMailAttachment

	// Process attachments from multipart form
	// if strings.ToLower(c.Request.Header.Get("x-skip-multipart")) != "true" {
	form, err := c.MultipartForm()
	if err != nil {
		logrus.Errorf("failed to parse multipart form: %v", err)
		c.String(http.StatusBadRequest, "invalid request: failed to parse form data")
		return
	}

	// Extract files from "attachments" form field
	if files, ok := form.File["attachments"]; ok {
		for _, fileHeader := range files {
			file, err := fileHeader.Open()
			if err != nil {
				logrus.Infof("failed to open attachment %s: %v", fileHeader.Filename, err)
				c.String(http.StatusBadRequest, "invalid request: failed to read attachment")
				return
			}
			defer file.Close()

			// Limit attachment size to 10MB per file
			data, err := io.ReadAll(io.LimitReader(file, 10*1024*1024+1))
			if err != nil || len(data) > 10*1024*1024 {
				c.String(http.StatusBadRequest, "invalid request: attachment too large or read error")
				return
			}

			attachments = append(attachments, service.SendMailAttachment{
				Filename: fileHeader.Filename,
				Data:     data,
			})
		}
	}

	// send actual mail via service layer (non-blocking, returns immediately after queuing the mail task)
	bytes, err := h.svc.SendMail(c.Request.Context(), service.SendMailInput{
		Body:        req.Body,
		Subject:     req.Subject,
		To:          req.To,
		Attachments: attachments,
	})

	if err != nil {
		logrus.Errorf("failed to send mail: %v", err)
		switch {
		case errors.Is(err, service.ErrInvalidMailInput):
			c.String(http.StatusBadRequest, "invalid mail payload")
		case errors.Is(err, service.ErrMailQueueFull):
			c.String(http.StatusServiceUnavailable, "mail service temporarily unavailable; try again later")
		case errors.Is(err, service.ErrDisabledMailer):
			c.String(http.StatusServiceUnavailable, "mailer is not configured")
		default:
			c.String(http.StatusServiceUnavailable, "failed to send mail")
		}
		return
	}

	humanFriendlyBytes := humanize.Bytes(uint64(bytes))
	c.String(http.StatusAccepted, "mail sent: %s", humanFriendlyBytes)
}

func deriveSubject(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}

	parts := strings.SplitSeq(trimmed, "\n")
	for part := range parts {
		line := strings.TrimSpace(part)
		if line == "" {
			continue
		}

		runes := []rune(line)
		if len(runes) <= generatedSubjectMaxLen {
			return line
		}

		return strings.TrimSpace(string(runes[:generatedSubjectMaxLen]))
	}

	return ""
}
