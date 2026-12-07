package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"voice-agent-system/internal/provider"
)

const historyModeColumnDefinition = "TEXT NOT NULL DEFAULT '" + provider.HistoryModeFinalResponseOnly + "'"

func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS speech_capabilities (
		capability_type TEXT PRIMARY KEY,
		provider TEXT NOT NULL,
		endpoint TEXT NOT NULL,
		output_codec TEXT NOT NULL DEFAULT '',
		enabled INTEGER NOT NULL DEFAULT 1,
		updated_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	if err := migrateUserRuntimeSettings(ctx, db); err != nil {
		return err
	}
	if err := resetMessagesTable(ctx, db); err != nil {
		return err
	}
	for _, column := range []struct {
		table      string
		name       string
		definition string
	}{
		{"turns", "input_mode", "TEXT NOT NULL DEFAULT 'text'"},
		{"turns", "runtime_type", "TEXT NOT NULL DEFAULT ''"},
		{"turns", "completed_at", "TEXT"},
		{"user_preferences", "language", "TEXT NOT NULL DEFAULT 'zh-CN'"},
		{"conversations", "primary_working_dir", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "additional_working_dirs", "TEXT NOT NULL DEFAULT '[]'"},
		{"conversations", "type", "TEXT NOT NULL DEFAULT 'conversation'"},
		{"conversations", "team_id", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "parent_conversation_id", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "side_chat_context", "TEXT NOT NULL DEFAULT '[]'"},
		{"conversations", "description", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "custom_instructions", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "primary_workspace", "TEXT NOT NULL DEFAULT '{}'"},
		{"conversations", "additional_workspaces", "TEXT NOT NULL DEFAULT '[]'"},
		{"conversations", "width_mode", "TEXT NOT NULL DEFAULT 'normal'"},
		{"conversations", "model_provider_id", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "model_id", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "reasoning_effort", "TEXT NOT NULL DEFAULT ''"},
		{"conversations", "tool_permission_mode", "TEXT NOT NULL DEFAULT 'approval'"},
		{"user_runtime_settings", "shell_network", "TEXT NOT NULL DEFAULT 'none'"},
		{"user_runtime_settings", "ssh_access", "TEXT NOT NULL DEFAULT 'none'"},
		{"user_runtime_settings", "file_access", "TEXT NOT NULL DEFAULT '{}'"},
		{"user_runtime_settings", "custom_instructions", "TEXT NOT NULL DEFAULT ''"},
		{"user_runtime_settings", "default_provider_id", "TEXT NOT NULL DEFAULT ''"},
		{"user_runtime_settings", "default_model_id", "TEXT NOT NULL DEFAULT ''"},
		{"user_runtime_settings", "reasoning_effort", "TEXT NOT NULL DEFAULT ''"},
		{"user_runtime_settings", "usage_prompted", "INTEGER NOT NULL DEFAULT 0"},
		{"user_runtime_settings", "usage_consent", "TEXT NOT NULL DEFAULT 'declined'"},
		{"custom_interfaces", "automation_prompt", "TEXT NOT NULL DEFAULT ''"},
		{"custom_interfaces", "automation_task_id", "TEXT NOT NULL DEFAULT ''"},
		{"conversation_participants", "schedule_enabled", "INTEGER NOT NULL DEFAULT 0"},
		{"scheduled_tasks", "expected_interface_id", "TEXT NOT NULL DEFAULT ''"},
		{"scheduled_tasks", "expected_interface_version", "INTEGER NOT NULL DEFAULT 0"},
		{"scheduled_tasks", "timezone", "TEXT NOT NULL DEFAULT 'Asia/Shanghai'"},
	} {
		if err := addColumnIfMissing(ctx, db, column.table, column.name, column.definition); err != nil {
			return err
		}
	}
	if err := migrateConversations(ctx, db); err != nil {
		return err
	}
	if err := migrateInterfaceAutomationTasks(ctx, db); err != nil {
		return err
	}
	// conversation_participants 的历史结构会被 migrateConversationMembers
	// 读取和写入，因此必须先补齐新增列，再迁移旧成员数据。
	if err := migrateConversationMembers(ctx, db); err != nil {
		return err
	}
	if err := migrateUserScopedTables(ctx, db); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations (version, applied_at) VALUES (1, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`)
	return err
}

func resetMessagesTable(ctx context.Context, db *sql.DB) error {
	var applied bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = 2)`).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	if _, err := db.ExecContext(ctx, `
		DROP TABLE IF EXISTS messages;
		CREATE TABLE messages (
			id TEXT PRIMARY KEY,
			conversation_id TEXT NOT NULL REFERENCES conversations(id),
			turn_id TEXT NOT NULL REFERENCES turns(id),
			message_kind TEXT NOT NULL,
			step_id TEXT NOT NULL,
			step_index INTEGER NOT NULL,
			role TEXT NOT NULL,
			text TEXT NOT NULL,
			metadata TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'completed',
			sequence INTEGER NOT NULL,
			created_at TEXT NOT NULL
		);`); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (2, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`)
	return err
}

// migrateInterfaceAutomationTasks upgrades tasks created before interface
// automations had a verifiable write contract. The interface version at the
// time of migration is the baseline; a later run must advance it.
func migrateInterfaceAutomationTasks(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		UPDATE scheduled_tasks
		SET expected_interface_id = (
			SELECT id FROM custom_interfaces WHERE custom_interfaces.automation_task_id = scheduled_tasks.id
		),
		expected_interface_version = (
			SELECT version FROM custom_interfaces WHERE custom_interfaces.automation_task_id = scheduled_tasks.id
		),
		prompt = prompt || char(10) || char(10) ||
			'这是一个可执行的界面自动化任务。必须调用 search_web 获取实时互联网内容，必要时调用 fetch_url 读取公开来源，最后必须调用 patch_interface 实际更新目标界面；没有成功更新界面不能结束任务。'
		WHERE expected_interface_id = ''
		  AND EXISTS (SELECT 1 FROM custom_interfaces WHERE custom_interfaces.automation_task_id = scheduled_tasks.id)`)
	return err
}

// migrateUserRuntimeSettings collapses the historical multi-Agent storage into
// one configuration row per owner. The compatibility Agent APIs read/write
// this row, so existing clients can upgrade without retaining an agents table.
func migrateUserRuntimeSettings(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS user_runtime_settings (
		owner_id TEXT PRIMARY KEY,
		system_prompt_mode TEXT NOT NULL DEFAULT 'code',
		system_prompt TEXT NOT NULL DEFAULT '',
		mcp_servers TEXT NOT NULL DEFAULT '[]',
		shell_network TEXT NOT NULL DEFAULT 'none',
		ssh_access TEXT NOT NULL DEFAULT 'none',
		history_mode `+historyModeColumnDefinition+`,
		updated_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	if err := addColumnIfMissing(ctx, db, "user_runtime_settings", "shell_network", "TEXT NOT NULL DEFAULT 'none'"); err != nil {
		return err
	}
	if err := addColumnIfMissing(ctx, db, "user_runtime_settings", "ssh_access", "TEXT NOT NULL DEFAULT 'none'"); err != nil {
		return err
	}
	if err := addColumnIfMissing(ctx, db, "user_runtime_settings", "history_mode", historyModeColumnDefinition); err != nil {
		return err
	}
	if err := addColumnIfMissing(ctx, db, "user_runtime_settings", "custom_instructions", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	var agentsExists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'agents')`).Scan(&agentsExists); err != nil {
		return err
	}
	if agentsExists {
		agentColumns, err := tableColumns(ctx, db, "agents")
		if err != nil {
			return err
		}
		agentColumn := func(name, fallback string) string {
			if _, ok := agentColumns[name]; ok {
				return name
			}
			return fallback
		}
		query := `INSERT OR IGNORE INTO user_runtime_settings (owner_id, system_prompt_mode, system_prompt, mcp_servers, shell_network, ssh_access, history_mode, updated_at)
			SELECT ` + agentColumn("owner_id", "''") + `, ` + agentColumn("system_prompt_mode", "'code'") + `, ` + agentColumn("system_prompt", "''") + `, ` + agentColumn("mcp_servers", "'[]'") + `, 'none', 'none', ?, ` + agentColumn("updated_at", "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')") + `
			FROM agents a
			WHERE a.` + agentColumn("updated_at", "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')") + ` = (SELECT MAX(a2.` + agentColumn("updated_at", "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')") + `) FROM agents a2 WHERE a2.` + agentColumn("owner_id", "''") + ` = a.` + agentColumn("owner_id", "''") + `)`
		if _, err := db.ExecContext(ctx, query, provider.HistoryModeFinalResponseOnly); err != nil {
			return err
		}
	}
	var tableSQL string
	err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'conversations'`).Scan(&tableSQL)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS agents`); err != nil {
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToUpper(tableSQL), "REFERENCES AGENTS") {
		if err := rebuildConversationsWithoutAgentForeignKey(ctx, db); err != nil {
			return err
		}
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`) }()
	_, err = db.ExecContext(ctx, `DROP TABLE IF EXISTS agents`)
	return err
}

func rebuildConversationsWithoutAgentForeignKey(ctx context.Context, db *sql.DB) error {
	columns, err := tableColumns(ctx, db, "conversations")
	if err != nil {
		return err
	}
	column := func(name, fallback string) string {
		if _, ok := columns[name]; ok {
			return name
		}
		return fallback
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`) }()
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS conversations_next`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE conversations_next (
		id TEXT PRIMARY KEY,
		owner_id TEXT NOT NULL,
		agent_id TEXT NOT NULL DEFAULT '',
		runtime_type TEXT NOT NULL DEFAULT '',
		primary_working_dir TEXT NOT NULL DEFAULT '',
		additional_working_dirs TEXT NOT NULL DEFAULT '[]',
		type TEXT NOT NULL DEFAULT 'conversation',
		team_id TEXT NOT NULL DEFAULT '',
		parent_conversation_id TEXT NOT NULL DEFAULT '',
		side_chat_context TEXT NOT NULL DEFAULT '[]',
		description TEXT NOT NULL DEFAULT '',
		primary_workspace TEXT NOT NULL DEFAULT '{}',
		additional_workspaces TEXT NOT NULL DEFAULT '[]',
		width_mode TEXT NOT NULL DEFAULT 'normal',
		model_provider_id TEXT NOT NULL DEFAULT '',
		model_id TEXT NOT NULL DEFAULT '',
		reasoning_effort TEXT NOT NULL DEFAULT '',
		tool_permission_mode TEXT NOT NULL DEFAULT 'approval',
		title TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'active',
		pinned INTEGER NOT NULL DEFAULT 0,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		last_message_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO conversations_next
		(id, owner_id, agent_id, runtime_type, primary_working_dir, additional_working_dirs, type, team_id, parent_conversation_id, side_chat_context, description, primary_workspace, additional_workspaces, width_mode, model_provider_id, model_id, reasoning_effort, tool_permission_mode, title, status, pinned, version, created_at, updated_at, last_message_at)
		SELECT id, owner_id, '', `+column("runtime_type", "''")+`, `+column("primary_working_dir", "''")+`, `+column("additional_working_dirs", "'[]'")+`, `+column("type", "'conversation'")+`, `+column("team_id", "''")+`, `+column("parent_conversation_id", "''")+`, `+column("side_chat_context", "'[]'")+`, `+column("description", "''")+`, `+column("primary_workspace", "'{}'")+`, `+column("additional_workspaces", "'[]'")+`, `+column("width_mode", "'normal'")+`, `+column("model_provider_id", "''")+`, `+column("model_id", "''")+`, `+column("reasoning_effort", "''")+`, `+column("tool_permission_mode", "'approval'")+`, title, status, `+column("pinned", "0")+`, `+column("version", "1")+`, created_at, updated_at, `+column("last_message_at", "updated_at")+` FROM conversations`)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE conversations`); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `ALTER TABLE conversations_next RENAME TO conversations`)
	return err
}

// migrateUserScopedTables removes the local users-table foreign keys from
// user-scoped data. Authentication-disabled deployments intentionally use a
// configured logical owner ID without creating a login account for it.
func migrateUserScopedTables(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`) }()

	for _, table := range []struct {
		name string
		sql  string
	}{
		{
			name: "user_preferences",
			sql: `CREATE TABLE user_preferences_next (
				owner_id TEXT PRIMARY KEY,
				theme TEXT NOT NULL DEFAULT 'blue-purple',
				language TEXT NOT NULL DEFAULT 'zh-CN',
				updated_at TEXT NOT NULL
			)`,
		},
		{
			name: "knowledge_bases",
			sql: `CREATE TABLE knowledge_bases_next (
				id TEXT PRIMARY KEY,
				owner_id TEXT NOT NULL,
				name TEXT NOT NULL,
				root_path TEXT NOT NULL,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				UNIQUE (owner_id, root_path)
			)`,
		},
		{
			name: "custom_interfaces",
			sql: `CREATE TABLE custom_interfaces_next (
				id TEXT PRIMARY KEY,
				owner_id TEXT NOT NULL,
				name TEXT NOT NULL,
				description TEXT NOT NULL DEFAULT '',
				schema_json TEXT NOT NULL,
				automation_prompt TEXT NOT NULL DEFAULT '',
				automation_task_id TEXT NOT NULL DEFAULT '',
				version INTEGER NOT NULL DEFAULT 1,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	} {
		var tableSQL string
		actualExists := true
		err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table.name).Scan(&tableSQL)
		if errors.Is(err, sql.ErrNoRows) {
			actualExists = false
		} else if err != nil {
			return err
		}
		if actualExists && !strings.Contains(strings.ToUpper(tableSQL), "REFERENCES USERS") {
			if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS `+table.name+`_legacy`); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS `+table.name+`_next`); err != nil {
				return err
			}
			continue
		}

		legacy := table.name + "_legacy"
		next := table.name + "_next"
		var legacyExists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, legacy).Scan(&legacyExists); err != nil {
			return err
		}
		if actualExists {
			if legacyExists {
				if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS `+legacy); err != nil {
					return err
				}
			}
			if _, err := db.ExecContext(ctx, `ALTER TABLE `+table.name+` RENAME TO `+legacy); err != nil {
				return err
			}
			legacyExists = true
		} else if !legacyExists {
			continue
		}
		if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS `+next); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, table.sql); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO `+next+` SELECT * FROM `+legacy); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `DROP TABLE `+legacy); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `ALTER TABLE `+next+` RENAME TO `+table.name); err != nil {
			return err
		}
		if table.name == "custom_interfaces" {
			if _, err := db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_custom_interfaces_owner_updated ON custom_interfaces(owner_id, updated_at DESC)`); err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateConversations(ctx context.Context, db *sql.DB) error {
	columns, err := tableColumns(ctx, db, "conversations")
	if err != nil {
		return err
	}
	// A runtime configuration belongs to the user. The legacy agent_id column
	// is retained only as an unreferenced compatibility field, so a table that
	// already has the modern runtime shape needs no further rebuild.
	if _, ok := columns["runtime_type"]; ok {
		return nil
	}
	// Rebuild through the same full-shape copier used when removing the old
	// Agent foreign key. This preserves optional columns already present in an
	// older database and fills only genuinely new fields with defaults.
	return rebuildConversationsWithoutAgentForeignKey(ctx, db)
}

func migrateConversationMembers(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `
		INSERT OR IGNORE INTO conversation_participants
		(id, conversation_id, person_id, name, description, role_description, position, is_leader, schedule_enabled, schedule_interval_seconds, status, created_at, updated_at)
		SELECT 'participant_' || cm.conversation_id || '_' || cm.person_id,
			cm.conversation_id, cm.person_id, p.name, p.description, cm.role_description, cm.position,
			CASE WHEN cm.position = 0 THEN 1 ELSE 0 END, 0, 300, 'idle', p.created_at, p.updated_at
		FROM conversation_members cm
		JOIN people p ON p.id = cm.person_id`); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
		INSERT OR IGNORE INTO conversation_participants
		(id, conversation_id, person_id, name, description, role_description, position, is_leader, schedule_enabled, schedule_interval_seconds, status, created_at, updated_at)
		SELECT 'leader_' || c.id, c.id, NULL, 'Leader', '负责分析当前对话并调度成员工作。', '对话调度负责人', 0, 1, 0, 300, 'idle', c.created_at, c.updated_at
		FROM conversations c
		WHERE NOT EXISTS (SELECT 1 FROM conversation_participants cm WHERE cm.conversation_id = c.id)`)
	return err
}

type columnInfo struct {
	notNull int
}

func tableColumns(ctx context.Context, db *sql.DB, table string) (map[string]columnInfo, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := make(map[string]columnInfo)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns[name] = columnInfo{notNull: notNull}
	}
	return columns, rows.Err()
}

func addColumnIfMissing(ctx context.Context, db *sql.DB, table string, name string, definition string) error {
	columns, err := tableColumns(ctx, db, table)
	if err != nil {
		return err
	}
	if _, ok := columns[name]; ok {
		return nil
	}
	_, err = db.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, name, definition))
	return err
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	email TEXT NOT NULL UNIQUE,
	password_hash BLOB NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_preferences (
	owner_id TEXT PRIMARY KEY,
	theme TEXT NOT NULL DEFAULT 'blue-purple',
	language TEXT NOT NULL DEFAULT 'zh-CN',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS knowledge_bases (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL,
	name TEXT NOT NULL,
	root_path TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (owner_id, root_path)
);

CREATE TABLE IF NOT EXISTS custom_interfaces (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	schema_json TEXT NOT NULL,
	automation_prompt TEXT NOT NULL DEFAULT '',
	automation_task_id TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS customui_settings (
	id TEXT PRIMARY KEY DEFAULT 'global',
	embed_allow_hosts TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL
);
INSERT OR IGNORE INTO customui_settings (id, embed_allow_hosts, updated_at) VALUES ('global', '[]', strftime('%Y-%m-%dT%H:%M:%fZ','now'));

CREATE INDEX IF NOT EXISTS idx_custom_interfaces_owner_updated
	ON custom_interfaces(owner_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS user_runtime_settings (
	owner_id TEXT PRIMARY KEY,
	system_prompt_mode TEXT NOT NULL DEFAULT 'code',
	system_prompt TEXT NOT NULL DEFAULT '',
	mcp_servers TEXT NOT NULL DEFAULT '[]',
	shell_network TEXT NOT NULL DEFAULT 'none',
	ssh_access TEXT NOT NULL DEFAULT 'none',
	history_mode ` + historyModeColumnDefinition + `,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS model_providers (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL,
	name TEXT NOT NULL,
	protocol TEXT NOT NULL,
	base_url TEXT NOT NULL,
	api_key TEXT NOT NULL DEFAULT '',
	models TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

	CREATE TABLE IF NOT EXISTS conversations (
		id TEXT PRIMARY KEY,
		owner_id TEXT NOT NULL,
		agent_id TEXT NOT NULL DEFAULT '',
		runtime_type TEXT NOT NULL DEFAULT '',
	parent_conversation_id TEXT NOT NULL DEFAULT '',
	side_chat_context TEXT NOT NULL DEFAULT '[]',
		primary_working_dir TEXT NOT NULL DEFAULT '',
		additional_working_dirs TEXT NOT NULL DEFAULT '[]',
		model_provider_id TEXT NOT NULL DEFAULT '',
		model_id TEXT NOT NULL DEFAULT '',
		reasoning_effort TEXT NOT NULL DEFAULT '',
		tool_permission_mode TEXT NOT NULL DEFAULT 'approval',
		title TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'active',
		pinned INTEGER NOT NULL DEFAULT 0,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		last_message_at TEXT NOT NULL
	);

CREATE TABLE IF NOT EXISTS turns (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL REFERENCES conversations(id),
	status TEXT NOT NULL,
		error_stage TEXT NOT NULL DEFAULT '',
		error_message TEXT NOT NULL DEFAULT '',
		input_mode TEXT NOT NULL DEFAULT 'text',
		runtime_type TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		completed_at TEXT
	);

CREATE TABLE IF NOT EXISTS messages (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL REFERENCES conversations(id),
	turn_id TEXT NOT NULL REFERENCES turns(id),
	message_kind TEXT NOT NULL,
	step_id TEXT NOT NULL,
	step_index INTEGER NOT NULL,
	role TEXT NOT NULL,
	text TEXT NOT NULL,
	metadata TEXT NOT NULL DEFAULT '{}',
	status TEXT NOT NULL DEFAULT 'completed',
	sequence INTEGER NOT NULL,
	created_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS conversation_summaries (
		id TEXT PRIMARY KEY,
		conversation_id TEXT NOT NULL REFERENCES conversations(id),
		from_sequence INTEGER NOT NULL,
		through_sequence INTEGER NOT NULL,
		summary_text TEXT NOT NULL,
		source_hash TEXT NOT NULL,
		token_count INTEGER NOT NULL DEFAULT 0,
		model TEXT NOT NULL DEFAULT '',
		prompt_version TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS runtime_bindings (
		conversation_id TEXT NOT NULL REFERENCES conversations(id),
		runtime_type TEXT NOT NULL,
		runtime_id TEXT NOT NULL,
		native_session_id TEXT NOT NULL,
		cwd TEXT NOT NULL DEFAULT '',
		metadata TEXT NOT NULL DEFAULT '{}',
		last_used_at TEXT NOT NULL,
		PRIMARY KEY (conversation_id, runtime_type, runtime_id)
	);

	CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	);

CREATE TABLE IF NOT EXISTS provider_calls (
	id TEXT PRIMARY KEY,
	turn_id TEXT NOT NULL REFERENCES turns(id),
	stage TEXT NOT NULL,
	provider TEXT NOT NULL,
	latency_ms INTEGER NOT NULL,
	status TEXT NOT NULL,
	error_code TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS bot_configs (
	owner_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 0,
	account_id TEXT NOT NULL DEFAULT '',
	token TEXT NOT NULL DEFAULT '',
	base_url TEXT NOT NULL DEFAULT '',
	default_agent_id TEXT NOT NULL DEFAULT '',
	working_dir TEXT NOT NULL DEFAULT '',
	sync_buffer TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_id, provider)
);

CREATE TABLE IF NOT EXISTS external_conversation_bindings (
	owner_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	external_chat_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL,
	context_token TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_id, provider, external_chat_id)
);

CREATE TABLE IF NOT EXISTS people (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS teams (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS team_members (
	team_id TEXT NOT NULL REFERENCES teams(id),
	person_id TEXT NOT NULL REFERENCES people(id),
	role_description TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (team_id, person_id)
);

CREATE TABLE IF NOT EXISTS conversation_members (
	conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
	person_id TEXT NOT NULL REFERENCES people(id),
	role_description TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (conversation_id, person_id)
);

CREATE TABLE IF NOT EXISTS conversation_participants (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
	person_id TEXT,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	role_description TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0,
	is_leader INTEGER NOT NULL DEFAULT 0,
	schedule_enabled INTEGER NOT NULL DEFAULT 0,
	schedule_interval_seconds INTEGER NOT NULL DEFAULT 300,
	status TEXT NOT NULL DEFAULT 'idle',
	last_scheduled_at TEXT,
	next_scheduled_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS member_dispatch_logs (
	id TEXT PRIMARY KEY,
	conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
	member_id TEXT NOT NULL REFERENCES conversation_participants(id) ON DELETE CASCADE,
	trigger TEXT NOT NULL,
	status TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	completed_at TEXT
);

CREATE TABLE IF NOT EXISTS scheduled_tasks (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	prompt TEXT NOT NULL,
	recurrence TEXT NOT NULL,
	interval_seconds INTEGER NOT NULL DEFAULT 0,
	cron_expression TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
	target_mode TEXT NOT NULL,
	conversation_id TEXT NOT NULL DEFAULT '',
	project_path TEXT NOT NULL DEFAULT '',
	agent_id TEXT NOT NULL DEFAULT '',
	model_provider_id TEXT NOT NULL DEFAULT '',
	model_id TEXT NOT NULL DEFAULT '',
	reasoning_effort TEXT NOT NULL DEFAULT '',
	primary_working_dir TEXT NOT NULL DEFAULT '',
	additional_working_dirs TEXT NOT NULL DEFAULT '[]',
	primary_mode TEXT NOT NULL DEFAULT 'direct',
	additional_modes TEXT NOT NULL DEFAULT '[]',
	mcp_servers TEXT NOT NULL DEFAULT '[]',
	active_skills TEXT NOT NULL DEFAULT '[]',
	expected_interface_id TEXT NOT NULL DEFAULT '',
	expected_interface_version INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'active',
	next_run_at TEXT,
	last_run_at TEXT,
	last_error TEXT NOT NULL DEFAULT '',
	run_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_scheduled_tasks_due
	ON scheduled_tasks(status, next_run_at);

CREATE TABLE IF NOT EXISTS scheduled_task_runs (
	id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
	conversation_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	error_message TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	completed_at TEXT
);
`
