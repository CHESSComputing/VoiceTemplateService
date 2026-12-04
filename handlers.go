// VoiceTemplateService: fill a JSON template by voice.
//
//	GET /create?template=<name | inline JSON>[&timeout=SECONDS]   -> voice UI
//	GET /api/template?template=...              -> parsed field list (JSON)
//	GET /healthz
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	srvConfig "github.com/CHESSComputing/golib/config"
	"github.com/gin-gonic/gin"
)

//go:embed static/html/*.html
var webFS embed.FS

var templatesDir = envOr("TEMPLATES_DIR", "./static/templates")

// ---------- handlers ----------

func renderIndex(c *gin.Context, status int, errMsg string) {
	c.HTML(status, "index.html", gin.H{"Error": errMsg, "Templates": listTemplates()})
}

func indexHandler(c *gin.Context) { renderIndex(c, http.StatusOK, "") }

func createHandler(c *gin.Context) {
	raw, source, err := loadTemplate(c.Query("template"))
	if err != nil {
		renderIndex(c, http.StatusBadRequest, err.Error())
		return
	}
	fields, err := parseTemplate(raw)
	if err != nil {
		renderIndex(c, http.StatusBadRequest, err.Error())
		return
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		pretty.Write(raw)
	}
	fieldsJSON, _ := json.Marshal(fields)
	c.HTML(http.StatusOK, "create.html", gin.H{
		"Source":         source,
		"TemplatePretty": pretty.String(),
		"FieldsJSON":     string(fieldsJSON),
		"Timeout":        resolveTimeout(c),
	})
}

func apiTemplateHandler(c *gin.Context) {
	raw, _, err := loadTemplate(c.Query("template"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	fields, err := parseTemplate(raw)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"fields": fields, "template": json.RawMessage(raw)})
}

// ---------- session tracking (answers reported by the browser) ----------
//
// Speech capture and parsing happen in the browser. The page reports each
// answer here so you can verify the flow server-side. This is in-memory and
// bounded; it is meant for testing/monitoring, not as durable storage.
// Set srvConfig.Config.VoiceTemplateService.RecordsDir to also write each finished record to disk.

type AnswerEvent struct {
	Index  int             `json:"index"`
	Field  string          `json:"field"`
	Type   string          `json:"type"`
	Heard  string          `json:"heard"`
	Value  json.RawMessage `json:"value"`
	Reason string          `json:"reason"` // voice | typed | skip | timeout | done
	At     time.Time       `json:"at"`
}

type Session struct {
	ID      string          `json:"id"`
	Answers []AnswerEvent   `json:"answers"`
	Record  json.RawMessage `json:"record,omitempty"`
	Updated time.Time       `json:"updated"`
}

const (
	maxSessions       = 1000
	maxAnswersPerSess = 1000
)

var (
	sessMu   sync.Mutex
	sessions = map[string]*Session{}
	idRe     = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
)

var errTooMany = errors.New("limit reached")

// mutate runs fn on the session (creating it if needed) under the lock.
func mutate(id string, fn func(s *Session) error) error {
	sessMu.Lock()
	defer sessMu.Unlock()
	s, ok := sessions[id]
	if !ok {
		if len(sessions) >= maxSessions {
			return errTooMany
		}
		s = &Session{ID: id}
		sessions[id] = s
	}
	s.Updated = time.Now().UTC()
	return fn(s)
}

func sessionID(c *gin.Context) (string, bool) {
	id := c.Param("id")
	if !idRe.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session id"})
		return "", false
	}
	return id, true
}

func answerHandler(c *gin.Context) {
	id, ok := sessionID(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var ev AnswerEvent
	if err := c.ShouldBindJSON(&ev); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return
	}
	ev.At = time.Now().UTC()
	n := 0
	err := mutate(id, func(s *Session) error {
		if len(s.Answers) >= maxAnswersPerSess {
			return errTooMany
		}
		s.Answers = append(s.Answers, ev)
		n = len(s.Answers)
		return nil
	})
	if err != nil {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
		return
	}
	log.Printf("[session %.8s] answer #%d field=%q type=%s reason=%s heard=%q value=%q",
		id, ev.Index+1, ev.Field, ev.Type, ev.Reason, ev.Heard, string(ev.Value))
	c.JSON(http.StatusOK, gin.H{"received": n})
}

func recordHandler(c *gin.Context) {
	id, ok := sessionID(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil || !json.Valid(body) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "body must be valid JSON"})
		return
	}
	if err := mutate(id, func(s *Session) error { s.Record = json.RawMessage(body); return nil }); err != nil {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
		return
	}
	log.Printf("[session %.8s] record received (%d bytes)", id, len(body))

	saved := ""
	dir := srvConfig.Config.VoiceTemplateService.RecordsDir
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			saved = filepath.Join(dir, fmt.Sprintf("%s-%d.json", id, time.Now().Unix()))
			if err := os.WriteFile(saved, body, 0o600); err != nil {
				log.Printf("[session %.8s] could not save record: %v", id, err)
				saved = ""
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "saved": saved})
}

func getSessionHandler(c *gin.Context) {
	id, ok := sessionID(c)
	if !ok {
		return
	}
	sessMu.Lock()
	s, found := sessions[id]
	var cp Session
	if found {
		cp = *s
		cp.Answers = append([]AnswerEvent(nil), s.Answers...)
	}
	sessMu.Unlock()
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such session"})
		return
	}
	c.JSON(http.StatusOK, cp)
}

func healthzHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
