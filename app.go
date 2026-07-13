package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Task struct {
	ID          string  `json:"id"`
	Content     string  `json:"content"`
	Description string  `json:"description"`
	Status      string  `json:"status"`
	Priority    string  `json:"priority"`
	Hide        bool    `json:"hide"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
	DeletedAt   *string `json:"deletedAt"`
}

var validStatuses = map[string]bool{
	"open": true, "closed": true, "ongoing": true, "hold": true, "review": true,
}
var validPriorities = map[string]bool{
	"low": true, "high": true, "critical": true,
}

type App struct {
	ctx context.Context
	db  *sql.DB
}

func NewApp() *App {
	return &App{}
}

// startup is called by Wails when the app boots.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	db, err := openDB()
	if err != nil {
		// In a real app, surface this via a Wails event so the frontend
		// can show "failed to open database" instead of silently breaking.
		panic(err)
	}
	a.db = db
}

// shutdown is called by Wails when the app closes.
func (a *App) shutdown(ctx context.Context) {
	if a.db != nil {
		_ = a.db.Close()
	}
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// ---------- CRUD ----------

func (a *App) CreateTask(content string) (Task, error) {
	if content == "" {
		return Task{}, errors.New("content cannot be empty")
	}

	t := Task{
		ID:        newID(),
		Content:   content,
		Status:    "open",
		Priority:  "high",
		CreatedAt: nowISO(),
		UpdatedAt: nowISO(),
	}

	_, err := a.db.Exec(
		`INSERT INTO tasks (id, content, description, status, priority, hide, created_at, updated_at, deleted_at)
		 VALUES (?, ?, '', ?, ?, 0, ?, ?, NULL)`,
		t.ID, t.Content, t.Status, t.Priority, t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		return Task{}, fmt.Errorf("insert task: %w", err)
	}
	return t, nil
}

func (a *App) ListTasks() ([]Task, error) {
	rows, err := a.db.Query(
		`SELECT id, content, description, status, priority, hide, created_at, updated_at, deleted_at
		 FROM tasks ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("query tasks: %w", err)
	}
	defer rows.Close()

	var tasks []Task
	for rows.Next() {
		var t Task
		var hideInt int
		if err := rows.Scan(&t.ID, &t.Content, &t.Description, &t.Status, &t.Priority,
			&hideInt, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt); err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		t.Hide = hideInt == 1
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Return [] rather than null over the JS bridge.
	if tasks == nil {
		tasks = []Task{}
	}
	return tasks, nil
}

func (a *App) UpdateTaskContent(id, content string) (Task, error) {
	if strings.TrimSpace(content) == "" {
		return Task{}, errors.New("content cannot be empty")
	}
	return a.updateField(id, "content", content)
}

func (a *App) UpdateTaskStatus(id, status string) (Task, error) {
	if !validStatuses[status] {
		return Task{}, fmt.Errorf("invalid status: %s", status)
	}
	return a.updateField(id, "status", status)
}

func (a *App) UpdateTaskPriority(id, priority string) (Task, error) {
	if !validPriorities[priority] {
		return Task{}, fmt.Errorf("invalid priority: %s", priority)
	}
	return a.updateField(id, "priority", priority)
}

func (a *App) UpdateTaskDescription(id, description string) (Task, error) {
	return a.updateField(id, "description", description)
}

func (a *App) ToggleTaskHide(id string) (Task, error) {
	t, err := a.getTask(id)
	if err != nil {
		return Task{}, err
	}
	newHide := 0
	if !t.Hide {
		newHide = 1
	}
	_, err = a.db.Exec(`UPDATE tasks SET hide = ?, updated_at = ? WHERE id = ?`, newHide, nowISO(), id)
	if err != nil {
		return Task{}, fmt.Errorf("toggle hide: %w", err)
	}
	return a.getTask(id)
}

func (a *App) SoftDeleteTask(id string) (Task, error) {
	_, err := a.db.Exec(`UPDATE tasks SET deleted_at = ?, updated_at = ? WHERE id = ?`, nowISO(), nowISO(), id)
	if err != nil {
		return Task{}, fmt.Errorf("soft delete: %w", err)
	}
	return a.getTask(id)
}

func (a *App) RestoreTask(id string) (Task, error) {
	_, err := a.db.Exec(`UPDATE tasks SET deleted_at = NULL, updated_at = ? WHERE id = ?`, nowISO(), id)
	if err != nil {
		return Task{}, fmt.Errorf("restore: %w", err)
	}
	return a.getTask(id)
}

func (a *App) PermanentDeleteTask(id string) error {
	_, err := a.db.Exec(`DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("permanent delete: %w", err)
	}
	return nil
}

// ---------- helpers ----------

func (a *App) updateField(id, field, value string) (Task, error) {
	query := fmt.Sprintf(`UPDATE tasks SET %s = ?, updated_at = ? WHERE id = ?`, field)
	_, err := a.db.Exec(query, value, nowISO(), id)
	if err != nil {
		return Task{}, fmt.Errorf("update %s: %w", field, err)
	}
	return a.getTask(id)
}

func (a *App) getTask(id string) (Task, error) {
	var t Task
	var hideInt int
	err := a.db.QueryRow(
		`SELECT id, content, description, status, priority, hide, created_at, updated_at, deleted_at
		 FROM tasks WHERE id = ?`, id,
	).Scan(&t.ID, &t.Content, &t.Description, &t.Status, &t.Priority,
		&hideInt, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt)
	if err != nil {
		return Task{}, fmt.Errorf("get task: %w", err)
	}
	t.Hide = hideInt == 1
	return t, nil
}
