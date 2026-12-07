package sqlite

import (
	"context"
	"database/sql"
	"time"

	"voice-agent-system/internal/conversation"
)

func (s *Store) CreatePerson(ctx context.Context, person conversation.Person) (conversation.Person, error) {
	now := time.Now().UTC()
	person.ID = ensureID(person.ID)
	person.CreatedAt = now
	person.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `INSERT INTO people (id, owner_id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, person.ID, person.OwnerID, person.Name, person.Description, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	return person, err
}

func (s *Store) ListPeople(ctx context.Context, ownerID string) ([]conversation.Person, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, owner_id, name, description, created_at, updated_at FROM people WHERE owner_id = ? ORDER BY updated_at DESC, id DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]conversation.Person, 0)
	for rows.Next() {
		var p conversation.Person
		var created, updated string
		if err := rows.Scan(&p.ID, &p.OwnerID, &p.Name, &p.Description, &created, &updated); err != nil {
			return nil, err
		}
		p.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, err
		}
		p.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (s *Store) UpdatePerson(ctx context.Context, person conversation.Person) (conversation.Person, error) {
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx, `UPDATE people SET name = ?, description = ?, updated_at = ? WHERE owner_id = ? AND id = ?`, person.Name, person.Description, now.Format(time.RFC3339Nano), person.OwnerID, person.ID)
	if err != nil {
		return person, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return person, err
	}
	if changed == 0 {
		return person, conversation.ErrNotFound
	}
	person.UpdatedAt = now
	return person, nil
}

func (s *Store) DeletePerson(ctx context.Context, ownerID, personID string) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_members tm JOIN teams t ON t.id = tm.team_id WHERE t.owner_id = ? AND tm.person_id = ?`, ownerID, personID).Scan(&count); err != nil {
		return err
	}
	var conversationCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_members cm JOIN conversations c ON c.id = cm.conversation_id WHERE c.owner_id = ? AND cm.person_id = ? AND c.status != 'deleted'`, ownerID, personID).Scan(&conversationCount); err != nil {
		return err
	}
	count += conversationCount
	if count > 0 {
		return conversation.ErrInvalidReference
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM people WHERE owner_id = ? AND id = ?`, ownerID, personID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return conversation.ErrNotFound
	}
	return nil
}

func (s *Store) CreateTeam(ctx context.Context, team conversation.Team) (conversation.Team, error) {
	now := time.Now().UTC()
	team.ID = ensureID(team.ID)
	team.CreatedAt = now
	team.UpdatedAt = now
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return team, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO teams (id, owner_id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, team.ID, team.OwnerID, team.Name, team.Description, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		return team, err
	}
	for _, member := range team.Members {
		if _, err = tx.ExecContext(ctx, `INSERT INTO team_members (team_id, person_id, role_description, position) VALUES (?, ?, ?, ?)`, team.ID, member.PersonID, member.RoleDescription, member.Position); err != nil {
			return team, err
		}
	}
	if err = tx.Commit(); err != nil {
		return team, err
	}
	return s.GetTeam(ctx, team.OwnerID, team.ID)
}

func (s *Store) UpdateTeam(ctx context.Context, team conversation.Team) (conversation.Team, error) {
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return team, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE teams SET name = ?, description = ?, updated_at = ? WHERE owner_id = ? AND id = ?`, team.Name, team.Description, now.Format(time.RFC3339Nano), team.OwnerID, team.ID)
	if err != nil {
		return team, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return team, err
	}
	if changed == 0 {
		return team, conversation.ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM team_members WHERE team_id = ?`, team.ID); err != nil {
		return team, err
	}
	for _, member := range team.Members {
		if _, err = tx.ExecContext(ctx, `INSERT INTO team_members (team_id, person_id, role_description, position) VALUES (?, ?, ?, ?)`, team.ID, member.PersonID, member.RoleDescription, member.Position); err != nil {
			return team, err
		}
	}
	if err = tx.Commit(); err != nil {
		return team, err
	}
	return s.GetTeam(ctx, team.OwnerID, team.ID)
}

func (s *Store) ListTeams(ctx context.Context, ownerID string) ([]conversation.Team, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM teams WHERE owner_id = ? ORDER BY updated_at DESC, id DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []conversation.Team
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		team, err := s.GetTeam(ctx, ownerID, id)
		if err != nil {
			return nil, err
		}
		result = append(result, team)
	}
	return result, rows.Err()
}

func (s *Store) GetTeam(ctx context.Context, ownerID, teamID string) (conversation.Team, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, owner_id, name, description, created_at, updated_at FROM teams WHERE owner_id = ? AND id = ?`, ownerID, teamID)
	var team conversation.Team
	var created, updated string
	if err := row.Scan(&team.ID, &team.OwnerID, &team.Name, &team.Description, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return team, conversation.ErrNotFound
		}
		return team, err
	}
	var err error
	team.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return team, err
	}
	team.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return team, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.owner_id, p.name, p.description, p.created_at, p.updated_at, tm.role_description, tm.position FROM team_members tm JOIN people p ON p.id = tm.person_id WHERE tm.team_id = ? ORDER BY tm.position ASC`, teamID)
	if err != nil {
		return team, err
	}
	defer rows.Close()
	for rows.Next() {
		var m conversation.TeamMember
		var createdAt, updatedAt string
		if err := rows.Scan(&m.Person.ID, &m.Person.OwnerID, &m.Person.Name, &m.Person.Description, &createdAt, &updatedAt, &m.RoleDescription, &m.Position); err != nil {
			return team, err
		}
		m.PersonID = m.Person.ID
		m.Person.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		m.Person.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
		team.Members = append(team.Members, m)
	}
	return team, rows.Err()
}
