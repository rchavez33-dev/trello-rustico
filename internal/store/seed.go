package store

import (
	"errors"
	"fmt"
	"time"

	"trello-rustico/internal/domain"
)

const (
	DemoUserEmail    = "examine@example.com"
	DemoUserName     = "Examine Demo"
	DemoUserPassword = "password"
)

// PasswordHasher hashes a plaintext password. Injected from internal/auth by
// cmd/server so internal/store never imports internal/auth.
type PasswordHasher func(password string) (string, error)

var errAlreadySeeded = errors.New("store: already seeded")

// SeedDemo idempotently populates the demo user and starter showcase board when
// the store has zero users. Returns (true, nil) if data was seeded, or (false, nil)
// if at least one user already exists.
func SeedDemo(st Store, hashPassword PasswordHasher, nowFn func() time.Time) (bool, error) {
	if st == nil {
		return false, errors.New("store: SeedDemo requires non-nil store")
	}
	if hashPassword == nil {
		return false, errors.New("store: SeedDemo requires non-nil hashPassword")
	}
	if nowFn == nil {
		nowFn = time.Now
	}

	// Fast read check avoids running PBKDF2 when already seeded.
	var hasUsers bool
	if err := st.Read(func(state *State) error {
		hasUsers = len(state.Users) > 0
		return nil
	}); err != nil {
		return false, fmt.Errorf("store: seed read check: %w", err)
	}
	if hasUsers {
		return false, nil
	}

	// Hash outside the write lock so CPU work does not block concurrent operations.
	passwordHash, err := hashPassword(DemoUserPassword)
	if err != nil {
		return false, fmt.Errorf("store: seed hash password: %w", err)
	}

	err = st.Update(func(state *State) error {
		if len(state.Users) > 0 {
			return errAlreadySeeded
		}

		now := nowFn().UTC()

		userID := domain.NewUserID()
		state.Users[userID] = &domain.User{
			ID:           userID,
			Email:        DemoUserEmail,
			Name:         DemoUserName,
			PasswordHash: passwordHash,
			CreatedAt:    now,
		}

		boardID := domain.NewBoardID()
		state.Boards[boardID] = &domain.Board{
			ID:          boardID,
			UserID:      userID,
			Title:       "Proyecto Trello Rústico",
			Description: "Tablero inicial de demostración con Markdown, hipervínculos, emojis, colores sobrios, árboles de tareas y relaciones entre tarjetas.",
			CreatedAt:   now,
			UpdatedAt:   now,
		}

		colTodoID := domain.NewColumnID()
		colDoingID := domain.NewColumnID()
		colDoneID := domain.NewColumnID()

		state.Columns[colTodoID] = &domain.Column{
			ID:        colTodoID,
			BoardID:   boardID,
			Title:     "Por hacer",
			Position:  0,
			CreatedAt: now,
			UpdatedAt: now,
		}
		state.Columns[colDoingID] = &domain.Column{
			ID:        colDoingID,
			BoardID:   boardID,
			Title:     "En progreso",
			Position:  1,
			CreatedAt: now,
			UpdatedAt: now,
		}
		state.Columns[colDoneID] = &domain.Column{
			ID:        colDoneID,
			BoardID:   boardID,
			Title:     "Completado",
			Position:  2,
			CreatedAt: now,
			UpdatedAt: now,
		}

		// Card 1: 3-level nested task tree (4/6 completed), markdown, link, navy color
		card1ID := domain.NewCardID()
		t1Root1ID := domain.NewTaskID()
		t1Root2ID := domain.NewTaskID()
		t1Child22ID := domain.NewTaskID()
		card1Tasks := []*domain.TaskNode{
			{
				ID:        t1Root1ID,
				CardID:    card1ID,
				ParentID:  nil,
				Title:     "Diseñar paquete de dominio puro",
				Completed: true,
				Position:  0,
				Children: []*domain.TaskNode{
					{
						ID:        domain.NewTaskID(),
						CardID:    card1ID,
						ParentID:  strPtr(t1Root1ID),
						Title:     "Definir entidades y validadores",
						Completed: true,
						Position:  0,
						Children:  []*domain.TaskNode{},
						CreatedAt: now,
						UpdatedAt: now,
					},
					{
						ID:        domain.NewTaskID(),
						CardID:    card1ID,
						ParentID:  strPtr(t1Root1ID),
						Title:     "Agregar pruebas unitarias",
						Completed: true,
						Position:  1,
						Children:  []*domain.TaskNode{},
						CreatedAt: now,
						UpdatedAt: now,
					},
				},
				CreatedAt: now,
				UpdatedAt: now,
			},
			{
				ID:        t1Root2ID,
				CardID:    card1ID,
				ParentID:  nil,
				Title:     "Implementar persistencia atómica",
				Completed: false,
				Position:  1,
				Children: []*domain.TaskNode{
					{
						ID:        domain.NewTaskID(),
						CardID:    card1ID,
						ParentID:  strPtr(t1Root2ID),
						Title:     "Escritura temporal + fsync + rename",
						Completed: true,
						Position:  0,
						Children:  []*domain.TaskNode{},
						CreatedAt: now,
						UpdatedAt: now,
					},
					{
						ID:        t1Child22ID,
						CardID:    card1ID,
						ParentID:  strPtr(t1Root2ID),
						Title:     "Pruebas de concurrencia con -race",
						Completed: false,
						Position:  1,
						Children: []*domain.TaskNode{
							{
								ID:        domain.NewTaskID(),
								CardID:    card1ID,
								ParentID:  strPtr(t1Child22ID),
								Title:     "Validar rollback ante errores",
								Completed: false,
								Position:  0,
								Children:  []*domain.TaskNode{},
								CreatedAt: now,
								UpdatedAt: now,
							},
						},
						CreatedAt: now,
						UpdatedAt: now,
					},
				},
				CreatedAt: now,
				UpdatedAt: now,
			},
		}
		card1 := &domain.Card{
			ID:       card1ID,
			BoardID:  boardID,
			ColumnID: colTodoID,
			Title:    "Definir arquitectura modular en Go",
			Description: "## Objetivo\n\nConstruir un backend **atómico** y *sin dependencias externas* usando `Go 1.24.3`:\n\n- Paquete `internal/domain` puro\n- Persistencia segura con `JSONStore`\n- Consulta la [Documentación Go](https://go.dev/doc/)",
			Position: 0,
			Color:    domain.ColorNavy,
			Emoji:    "🏗️",
			Emojis:   []string{"🏗️", "📋"},
			Links: []domain.CardLink{
				{
					ID:        domain.NewLinkID(),
					Title:     "Go Standard Library",
					URL:       "https://pkg.go.dev/std",
					CreatedAt: now,
				},
			},
			Attachments: []domain.Attachment{},
			Tasks:       card1Tasks,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		card1.Normalize(2)
		state.Cards[card1ID] = card1

		// Card 2: steel color, blockquote + fenced css, link, 2-level task tree (0/2)
		card2ID := domain.NewCardID()
		t2RootID := domain.NewTaskID()
		card2 := &domain.Card{
			ID:       card2ID,
			BoardID:  boardID,
			ColumnID: colTodoID,
			Title:    "Diseñar interfaz minimalista border-line",
			Description: "> Líneas finas de `1px solid` y paleta azul marino sobria sin sombras pesadas.\n\n```css\n:root {\n  --accent-navy: #162A45;\n  --border-hairline: #D5DCE6;\n}\n```",
			Position: 1,
			Color:    domain.ColorSteel,
			Emoji:    "🎨",
			Emojis:   []string{"🎨", "✨"},
			Links: []domain.CardLink{
				{
					ID:        domain.NewLinkID(),
					Title:     "MDN Dialog Element",
					URL:       "https://developer.mozilla.org/en-US/docs/Web/HTML/Element/dialog",
					CreatedAt: now,
				},
			},
			Attachments: []domain.Attachment{},
			Tasks: []*domain.TaskNode{
				{
					ID:        t2RootID,
					CardID:    card2ID,
					ParentID:  nil,
					Title:     "Definir tokens CSS sobrios",
					Completed: false,
					Position:  0,
					Children: []*domain.TaskNode{
						{
							ID:        domain.NewTaskID(),
							CardID:    card2ID,
							ParentID:  strPtr(t2RootID),
							Title:     "Verificar contraste WCAG AA",
							Completed: false,
							Position:  0,
							Children:  []*domain.TaskNode{},
							CreatedAt: now,
							UpdatedAt: now,
						},
					},
					CreatedAt: now,
					UpdatedAt: now,
				},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		card2.Normalize(1)
		state.Cards[card2ID] = card2

		// Card 3: amber color, 5+1 min session control, 2-level task tree (1/4)
		card3ID := domain.NewCardID()
		t3RootID := domain.NewTaskID()
		card3 := &domain.Card{
			ID:       card3ID,
			BoardID:  boardID,
			ColumnID: colDoingID,
			Title:    "Control de sesión 5+1 min y seguridad",
			Description: "Al cumplir **5 minutos** de inactividad se muestra un diálogo con cuenta regresiva de **1 minuto** antes del cierre automático.\n\nLas contraseñas se protegen con `PBKDF2-HMAC-SHA256`.",
			Position: 0,
			Color:    domain.ColorAmber,
			Emoji:    "⏱️",
			Emojis:   []string{"⏱️", "🔒"},
			Links: []domain.CardLink{
				{
					ID:        domain.NewLinkID(),
					Title:     "OWASP Password Storage",
					URL:       "https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html",
					CreatedAt: now,
				},
			},
			Attachments: []domain.Attachment{},
			Tasks: []*domain.TaskNode{
				{
					ID:        t3RootID,
					CardID:    card3ID,
					ParentID:  nil,
					Title:     "Flujo de expiración por inactividad",
					Completed: false,
					Position:  0,
					Children: []*domain.TaskNode{
						{
							ID:        domain.NewTaskID(),
							CardID:    card3ID,
							ParentID:  strPtr(t3RootID),
							Title:     "Endpoint pasivo GET /api/auth/session",
							Completed: true,
							Position:  0,
							Children:  []*domain.TaskNode{},
							CreatedAt: now,
							UpdatedAt: now,
						},
						{
							ID:        domain.NewTaskID(),
							CardID:    card3ID,
							ParentID:  strPtr(t3RootID),
							Title:     "Extensión explícita POST /api/auth/extend",
							Completed: false,
							Position:  1,
							Children:  []*domain.TaskNode{},
							CreatedAt: now,
							UpdatedAt: now,
						},
						{
							ID:        domain.NewTaskID(),
							CardID:    card3ID,
							ParentID:  strPtr(t3RootID),
							Title:     "Diálogo con cuenta regresiva 01:00 -> 00:00",
							Completed: false,
							Position:  2,
							Children:  []*domain.TaskNode{},
							CreatedAt: now,
							UpdatedAt: now,
						},
					},
					CreatedAt: now,
					UpdatedAt: now,
				},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		card3.Normalize(1)
		state.Cards[card3ID] = card3

		// Card 4: plum color, no links, no tasks (matches no_tasks filter)
		card4ID := domain.NewCardID()
		card4 := &domain.Card{
			ID:          card4ID,
			BoardID:     boardID,
			ColumnID:    colDoingID,
			Title:       "Filtros combinables y relaciones entre tarjetas",
			Description: "Soporta filtros **AND** por texto, color, columna, emoji, tareas y relaciones tipadas (`blocks`, `depends_on`, `relates_to`, `duplicates`, `parent_of`).",
			Position:    1,
			Color:       domain.ColorPlum,
			Emoji:       "🔗",
			Emojis:      []string{"🔗", "🔍"},
			Links:       []domain.CardLink{},
			Attachments: []domain.Attachment{},
			Tasks:       []*domain.TaskNode{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		card4.Normalize(1)
		state.Cards[card4ID] = card4

		// Card 5: sage color, all tasks completed (matches task_status=completed)
		card5ID := domain.NewCardID()
		card5 := &domain.Card{
			ID:          card5ID,
			BoardID:     boardID,
			ColumnID:    colDoneID,
			Title:       "Configuración inicial del proyecto",
			Description: "Módulo **Go 1.24.3** sin dependencias externas verificado con `go test -race ./...`.",
			Position:    0,
			Color:       domain.ColorSage,
			Emoji:       "✅",
			Emojis:      []string{"✅", "🚀"},
			Links:       []domain.CardLink{},
			Attachments: []domain.Attachment{},
			Tasks: []*domain.TaskNode{
				{
					ID:        domain.NewTaskID(),
					CardID:    card5ID,
					ParentID:  nil,
					Title:     "Inicializar go.mod sin dependencias",
					Completed: true,
					Position:  0,
					Children:  []*domain.TaskNode{},
					CreatedAt: now,
					UpdatedAt: now,
				},
				{
					ID:        domain.NewTaskID(),
					CardID:    card5ID,
					ParentID:  nil,
					Title:     "Configurar embed de activos web",
					Completed: true,
					Position:  1,
					Children:  []*domain.TaskNode{},
					CreatedAt: now,
					UpdatedAt: now,
				},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		card5.Normalize(1)
		state.Cards[card5ID] = card5

		// Valid, acyclic relations
		rel1ID := domain.NewRelationID()
		state.Relations[rel1ID] = &domain.CardRelation{
			ID:           rel1ID,
			BoardID:      boardID,
			SourceCardID: card1ID,
			TargetCardID: card3ID,
			Type:         domain.RelationBlocks,
			CreatedAt:    now,
		}

		rel2ID := domain.NewRelationID()
		state.Relations[rel2ID] = &domain.CardRelation{
			ID:           rel2ID,
			BoardID:      boardID,
			SourceCardID: card2ID,
			TargetCardID: card4ID,
			Type:         domain.RelationRelatesTo,
			CreatedAt:    now,
		}

		rel3ID := domain.NewRelationID()
		state.Relations[rel3ID] = &domain.CardRelation{
			ID:           rel3ID,
			BoardID:      boardID,
			SourceCardID: card5ID,
			TargetCardID: card1ID,
			Type:         domain.RelationRelatesTo,
			CreatedAt:    now,
		}

		return nil
	})
	if errors.Is(err, errAlreadySeeded) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: seed update: %w", err)
	}
	return true, nil
}

func strPtr(s string) *string {
	v := s
	return &v
}
