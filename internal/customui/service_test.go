package customui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"voice-agent-system/internal/scheduledtask"
)

type fakeAutomationTasks struct {
	items map[string]scheduledtask.Task
	runs  map[string]int
}

func (f *fakeAutomationTasks) Create(_ context.Context, task scheduledtask.Task) (scheduledtask.Task, error) {
	if task.ID == "" {
		task.ID = "task-test"
	}
	f.items[task.ID] = task
	return task, nil
}
func (f *fakeAutomationTasks) Get(_ context.Context, ownerID, id string) (scheduledtask.Task, error) {
	task, ok := f.items[id]
	if !ok || task.OwnerID != ownerID {
		return scheduledtask.Task{}, scheduledtask.ErrNotFound
	}
	return task, nil
}
func (f *fakeAutomationTasks) Update(_ context.Context, task scheduledtask.Task) (scheduledtask.Task, error) {
	if _, ok := f.items[task.ID]; !ok {
		return scheduledtask.Task{}, scheduledtask.ErrNotFound
	}
	f.items[task.ID] = task
	return task, nil
}
func (f *fakeAutomationTasks) Delete(_ context.Context, ownerID, id string) error {
	task, err := f.Get(context.Background(), ownerID, id)
	if err != nil {
		return err
	}
	delete(f.items, task.ID)
	return nil
}
func (f *fakeAutomationTasks) RunNow(_ context.Context, ownerID, id string) error {
	if _, err := f.Get(context.Background(), ownerID, id); err != nil {
		return err
	}
	f.runs[id]++
	return nil
}

type memoryRepository struct {
	items    map[string]Interface
	settings InterfaceSettings
}

func (r *memoryRepository) GetInterfaceSettings(_ context.Context) (InterfaceSettings, error) {
	return r.settings, nil
}

func (r *memoryRepository) SaveInterfaceSettings(_ context.Context, settings InterfaceSettings) (InterfaceSettings, error) {
	r.settings = settings
	return settings, nil
}

func (r *memoryRepository) CreateInterface(_ context.Context, item Interface) (Interface, error) {
	r.items[item.ID] = item
	return item, nil
}

func (r *memoryRepository) GetInterface(_ context.Context, ownerID, id string) (Interface, error) {
	item, ok := r.items[id]
	if !ok || item.OwnerID != ownerID {
		return Interface{}, ErrNotFound
	}
	return item, nil
}

func (r *memoryRepository) ListInterfaces(_ context.Context, ownerID string) ([]Interface, error) {
	result := make([]Interface, 0)
	for _, item := range r.items {
		if item.OwnerID == ownerID {
			result = append(result, item)
		}
	}
	return result, nil
}

func (r *memoryRepository) UpdateInterface(_ context.Context, item Interface) (Interface, error) {
	current, ok := r.items[item.ID]
	if !ok || current.OwnerID != item.OwnerID {
		return Interface{}, ErrNotFound
	}
	if current.Version != item.Version-1 {
		return Interface{}, ErrConflict
	}
	r.items[item.ID] = item
	return item, nil
}

func (r *memoryRepository) DeleteInterface(_ context.Context, ownerID, id string) error {
	item, ok := r.items[id]
	if !ok || item.OwnerID != ownerID {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}

func validSchema() string {
	return `{"version":1,"layout":"grid","columns":12,"elements":[{"id":"title","type":"heading","span":12,"props":{"text":"状态"}}]}`
}

func TestValidateSchemaRejectsUnsafeAndUnknownElements(t *testing.T) {
	tests := []string{
		`{"version":1,"elements":[{"type":"unknown"}]}`,
		`{"version":1,"elements":[{"type":"text","props":{"text":"<script>alert(1)</script>"}}]}`,
		`{"version":2,"elements":[]}`,
	}
	for _, raw := range tests {
		if err := ValidateSchema(raw); err == nil {
			t.Fatalf("ValidateSchema(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestValidateSchemaAcceptsRichInterfaceElements(t *testing.T) {
	raw := `{
  "version": 1,
  "layout": "grid",
  "columns": 12,
  "elements": [
    {"type":"link","props":{"text":"查看原文","url":"https://example.com/news"}},
    {"type":"line_chart","props":{"labels":["周一","周二"],"values":[10,12]}},
    {"type":"bar_chart","props":{"labels":["A","B"],"series":[{"name":"数量","values":[3,7]}]}},
    {"type":"pie_chart","props":{"labels":["成功","失败"],"values":[8,2]}},
    {"type":"chart","props":{"variant":"line","labels":["一"],"values":[1]}},
    {"type":"audio","props":{"title":"播客","src":"https://example.com/audio.mp3","controls":true}},
    {"type":"video","props":{"title":"演示","src":"https://example.com/video.mp4","controls":true}}
  ]
}`
	if err := ValidateSchema(raw); err != nil {
		t.Fatalf("ValidateSchema rich elements: %v", err)
	}
}

func TestServiceCreatesAndPatchesOwnedInterface(t *testing.T) {
	repo := &memoryRepository{items: map[string]Interface{}}
	service := NewService(repo)
	ctx := context.Background()

	item, err := service.Create(ctx, "owner-a", "监控看板", "设备状态", validSchema())
	if err != nil {
		t.Fatal(err)
	}
	if item.Version != 1 || item.SchemaJSON == "" {
		t.Fatalf("created item = %#v", item)
	}

	name := "家庭设备"
	updated, err := service.Patch(ctx, "owner-a", item.ID, PatchInput{Name: &name, Version: &item.Version})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || updated.Version != 2 {
		t.Fatalf("updated item = %#v", updated)
	}

	if _, err := service.Get(ctx, "owner-b", item.ID); err != ErrNotFound {
		t.Fatalf("cross-owner get = %v, want %v", err, ErrNotFound)
	}
	if _, err := service.Patch(ctx, "owner-a", item.ID, PatchInput{Name: &name, Version: &item.Version}); err != ErrConflict {
		t.Fatalf("stale patch = %v, want %v", err, ErrConflict)
	}
}

func TestServiceNormalizesSchemaAndUpdatesTimestamp(t *testing.T) {
	repo := &memoryRepository{items: map[string]Interface{}}
	service := NewService(repo)
	item, err := service.Create(context.Background(), "owner", "开发工具", "", ` { "version": 1, "elements": [] } `)
	if err != nil {
		t.Fatal(err)
	}
	var normalized map[string]any
	if err := json.Unmarshal([]byte(item.SchemaJSON), &normalized); err != nil {
		t.Fatalf("normalized schema is invalid JSON: %v", err)
	}
	if normalized["version"] != float64(1) {
		t.Fatalf("normalized schema version = %#v", normalized["version"])
	}
	if elements, ok := normalized["elements"].([]any); !ok || len(elements) != 0 {
		t.Fatalf("normalized schema elements = %#v", normalized["elements"])
	}
	if item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() {
		t.Fatalf("timestamps were not set: %#v", item)
	}
	if item.UpdatedAt.Before(item.CreatedAt.Add(-time.Second)) {
		t.Fatalf("updated timestamp precedes creation: %#v", item)
	}
}

func TestAutomationServiceBindsCommandToSharedTask(t *testing.T) {
	repo := &memoryRepository{items: map[string]Interface{}}
	interfaces := NewService(repo)
	item, err := interfaces.Create(context.Background(), "owner", "资讯看板", "每日资讯", validSchema())
	if err != nil {
		t.Fatal(err)
	}
	tasks := &fakeAutomationTasks{items: map[string]scheduledtask.Task{}, runs: map[string]int{}}
	automations := NewAutomationService(repo, tasks)
	configured, err := automations.Save(context.Background(), "owner", item.ID, AutomationInput{
		Prompt: "获取今日 AI 资讯并更新界面", Recurrence: scheduledtask.RecurrenceCron,
		CronExpression: "0 9 * * *", Enabled: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if configured.TaskID == "" || configured.Prompt == "" || configured.Status != scheduledtask.StatusPaused {
		t.Fatalf("configured automation = %#v", configured)
	}
	task := tasks.items[configured.TaskID]
	if task.TargetMode != scheduledtask.TargetNew || !strings.Contains(task.Prompt, item.ID) || !strings.Contains(task.Prompt, "获取今日 AI 资讯") {
		t.Fatalf("bound task = %#v", task)
	}
	if err := automations.RunNow(context.Background(), "owner", item.ID); err != nil {
		t.Fatal(err)
	}
	if tasks.runs[configured.TaskID] != 1 {
		t.Fatalf("manual runs = %d", tasks.runs[configured.TaskID])
	}
	if err := automations.DeleteInterface(context.Background(), "owner", item.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := tasks.items[configured.TaskID]; ok {
		t.Fatal("bound task was not deleted with interface")
	}
}

// The agent tools write the interface command through the same Save path as
// the management page, so the command the agent saves is the one the page shows.
func TestAutomationServiceSaveUpdatesTheCommandThePageShows(t *testing.T) {
	repo := &memoryRepository{items: map[string]Interface{}}
	interfaces := NewService(repo)
	item, err := interfaces.Create(context.Background(), "owner", "资讯看板", "每日资讯", validSchema())
	if err != nil {
		t.Fatal(err)
	}
	tasks := &fakeAutomationTasks{items: map[string]scheduledtask.Task{}, runs: map[string]int{}}
	automations := NewAutomationService(repo, tasks)

	// An interface without a command reports no prompt and no task.
	before, err := automations.Get(context.Background(), "owner", item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Prompt != "" || before.TaskID != "" {
		t.Fatalf("a new interface must report no command, got %#v", before)
	}

	first, err := automations.Save(context.Background(), "owner", item.ID, AutomationInput{Prompt: "获取今日 AI 资讯", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetInterface(context.Background(), "owner", item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.AutomationPrompt != "获取今日 AI 资讯" || stored.AutomationTaskID != first.TaskID {
		t.Fatalf("interface row does not hold the saved command: %#v", stored)
	}
	if stored.Version != item.Version+1 {
		t.Fatalf("saving a command must advance the interface version, got %d want %d", stored.Version, item.Version+1)
	}
	if !first.Enabled {
		t.Fatalf("an enabled command must report enabled, got %#v", first)
	}

	// Replacing the command reuses the same task instead of creating another.
	second, err := automations.Save(context.Background(), "owner", item.ID, AutomationInput{
		Prompt: "汇总本周告警", Recurrence: scheduledtask.RecurrenceCron, CronExpression: "0 9 * * 1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.TaskID != first.TaskID {
		t.Fatalf("replacing a command created a second task: %q then %q", first.TaskID, second.TaskID)
	}
	if len(tasks.items) != 1 {
		t.Fatalf("expected exactly one scheduler task, got %d", len(tasks.items))
	}
	task := tasks.items[second.TaskID]
	if !strings.Contains(task.Prompt, "汇总本周告警") || strings.Contains(task.Prompt, "获取今日 AI 资讯") {
		t.Fatalf("scheduler task still carries the old command: %q", task.Prompt)
	}
	if task.Recurrence != scheduledtask.RecurrenceCron || task.CronExpression != "0 9 * * 1" {
		t.Fatalf("schedule was not replaced: %#v", task)
	}
	if task.ExpectedInterfaceVersion != stored.Version+1 {
		t.Fatalf("the task must verify against the next interface version, got %d", task.ExpectedInterfaceVersion)
	}
	if repo.items[item.ID].Version != item.Version+2 {
		t.Fatalf("interface version = %d, want %d", repo.items[item.ID].Version, item.Version+2)
	}
}

func TestValidateSchemaAcceptsHTMLFragment(t *testing.T) {
	ok := `{"version":1,"layout":"grid","columns":12,"elements":[{"id":"panel","type":"html","span":12,"props":{"content":"<div style=\"font:14px sans-serif\"><b>节点状态</b><p>web-1 UP</p></div>"}}]}`
	if err := ValidateSchema(ok); err != nil {
		t.Fatalf("self-contained html fragment should validate: %v", err)
	}

	blocked := map[string]string{
		"script src":      `{"version":1,"elements":[{"id":"x","type":"html","props":{"content":"<script src=\"https://evil.test/x.js\"></script>"}}]}`,
		"fetch":           `{"version":1,"elements":[{"id":"x","type":"html","props":{"content":"<script>fetch(\"https://evil.test\")</script>"}}]}`,
		"localStorage":    `{"version":1,"elements":[{"id":"x","type":"html","props":{"content":"<script>localStorage.getItem(\"t\")</script>"}}]}`,
		"postmessage":     `{"version":1,"elements":[{"id":"x","type":"html","props":{"content":"<script>parent.postMessage(1,\"*\")</script>"}}]}`,
		"missing content": `{"version":1,"elements":[{"id":"x","type":"html","props":{}}]}`,
	}
	for name, raw := range blocked {
		if err := ValidateSchema(raw); err == nil {
			t.Fatalf("%s should be rejected", name)
		}
	}
}

func TestValidateSchemaEmbedElement(t *testing.T) {
	ok := `{"version":1,"elements":[{"id":"g","type":"embed","props":{"url":"http://grafana.internal:3000/d/abc?kiosk"}}]}`
	if err := ValidateSchema(ok); err != nil {
		t.Fatalf("embed with http url should validate: %v", err)
	}
	bad := map[string]string{
		"javascript scheme": `{"version":1,"elements":[{"id":"g","type":"embed","props":{"url":"javascript:alert(1)"}}]}`,
		"missing url":       `{"version":1,"elements":[{"id":"g","type":"embed","props":{}}]}`,
	}
	for name, raw := range bad {
		if err := ValidateSchema(raw); err == nil {
			t.Fatalf("%s should be rejected", name)
		}
	}
}

func TestEmbedAllowedHost(t *testing.T) {
	allowed := []string{"grafana.internal:3000", "kibana.internal"}
	cases := map[string]bool{
		"http://grafana.internal:3000/d/abc":  true,
		"https://Grafana.Internal:3000/d/abc": true,
		"http://user@grafana.internal:3000/x": true,
		"http://grafana.internal:3000:9000/x": false,
		"http://evil.test/d":                  false,
		"http://grafana.internal:3000.evil/x": false,
	}
	for raw, want := range cases {
		if got := EmbedAllowedHost(raw, allowed); got != want {
			t.Fatalf("EmbedAllowedHost(%q) = %v, want %v", raw, got, want)
		}
	}
	if EmbedAllowedHost("http://any/", nil) {
		t.Fatalf("empty allow list must reject")
	}
}

// The embed allow-list persists through the repository and refreshes the
// in-memory cache used by schema validation.
func TestUpdateEmbedAllowHostsRoundTrip(t *testing.T) {
	repo := &memoryRepository{items: map[string]Interface{}}
	service := NewService(repo)
	settings, err := service.UpdateEmbedAllowHosts(context.Background(), []string{" Grafana.Internal:3000 ", "kibana.internal", "kibana.internal", "  "})
	if err != nil {
		t.Fatalf("update allow hosts: %v", err)
	}
	if len(settings.EmbedAllowHosts) != 2 || settings.EmbedAllowHosts[0] != "grafana.internal:3000" {
		t.Fatalf("normalized hosts = %#v", settings.EmbedAllowHosts)
	}
	if !EmbedAllowedHost("http://grafana.internal:3000/d/x", settings.EmbedAllowHosts) {
		t.Fatalf("updated list should admit grafana host")
	}
	// Invalid hosts are rejected.
	if _, err := service.UpdateEmbedAllowHosts(context.Background(), []string{"bad host"}); err == nil {
		t.Fatalf("host with a space should be rejected")
	}
}
