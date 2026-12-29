package tasktree

import (
	"slices"
	"time"

	"trello-rustico/internal/domain"
	"trello-rustico/internal/store"
)

// Service manages recursive hierarchical task trees inside cards.
type Service struct {
	store store.Store
	clock func() time.Time
}

// NewService creates a tasktree Service.
func NewService(st store.Store, clock func() time.Time) *Service {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Service{store: st, clock: clock}
}

// List returns the full task tree and summary for an owned card.
func (s *Service) List(userID, cardID string) ([]*domain.TaskNode, domain.TaskSummary, error) {
	var tasks []*domain.TaskNode
	var summary domain.TaskSummary
	err := s.store.Read(func(st *store.State) error {
		c, _, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		c.Normalize(0)
		tasks = c.Tasks
		summary = c.TaskSummary
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, domain.TaskSummary{}, err
		}
		return nil, domain.TaskSummary{}, domain.ErrInternal(err)
	}
	return tasks, summary, nil
}

// Create adds a root or child task node, enforcing MaxTaskDepth (10).
func (s *Service) Create(userID, cardID string, parentID *string, rawTitle string, position *int) (*domain.TaskNode, []*domain.TaskNode, domain.TaskSummary, error) {
	title, err := domain.ValidateTitle(rawTitle, "title")
	if err != nil {
		return nil, nil, domain.TaskSummary{}, err
	}

	var created *domain.TaskNode
	var all []*domain.TaskNode
	var summary domain.TaskSummary

	err = s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		now := s.clock().UTC()
		node := &domain.TaskNode{
			ID:        domain.NewTaskID(),
			CardID:    cardID,
			Title:     title,
			Completed: false,
			Children:  []*domain.TaskNode{},
			CreatedAt: now,
			UpdatedAt: now,
		}

		if parentID == nil || *parentID == "" {
			pos := len(c.Tasks)
			if position != nil {
				pos = clamp(*position, len(c.Tasks))
			}
			c.Tasks = slices.Insert(c.Tasks, pos, node)
			normalizePositions(c.Tasks)
		} else {
			pid := *parentID
			parent, depth := findNodeWithDepth(c.Tasks, pid, 1)
			if parent == nil {
				return domain.ErrNotFound("Tarea padre no encontrada")
			}
			if depth >= domain.MaxTaskDepth {
				return domain.ErrTaskCycle("Se excede la profundidad máxima de 10 niveles de subtareas")
			}
			node.ParentID = &pid
			pos := len(parent.Children)
			if position != nil {
				pos = clamp(*position, len(parent.Children))
			}
			parent.Children = slices.Insert(parent.Children, pos, node)
			normalizePositions(parent.Children)
		}

		c.UpdatedAt = now
		b.UpdatedAt = now
		c.Normalize(0)
		created = cloneTaskNode(node)
		all = cloneTaskSlice(c.Tasks)
		summary = c.TaskSummary
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, nil, domain.TaskSummary{}, err
		}
		return nil, nil, domain.TaskSummary{}, domain.ErrInternal(err)
	}
	return created, all, summary, nil
}

// Update modifies a task's title and/or completion status (optionally cascading to children).
func (s *Service) Update(userID, cardID, taskID string, rawTitle *string, completed *bool, cascadeChildren bool) (*domain.TaskNode, []*domain.TaskNode, domain.TaskSummary, error) {
	var title string
	if rawTitle != nil {
		var err error
		title, err = domain.ValidateTitle(*rawTitle, "title")
		if err != nil {
			return nil, nil, domain.TaskSummary{}, err
		}
	}

	var updated *domain.TaskNode
	var all []*domain.TaskNode
	var summary domain.TaskSummary

	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		node, _ := findNodeWithDepth(c.Tasks, taskID, 1)
		if node == nil {
			return domain.ErrNotFound("Tarea no encontrada")
		}
		now := s.clock().UTC()
		if rawTitle != nil {
			node.Title = title
		}
		if completed != nil {
			node.Completed = *completed
			if cascadeChildren {
				setDescendantsCompleted(node.Children, *completed, now)
			}
		}
		node.UpdatedAt = now
		c.UpdatedAt = now
		b.UpdatedAt = now
		c.Normalize(0)

		updated = cloneTaskNode(node)
		all = cloneTaskSlice(c.Tasks)
		summary = c.TaskSummary
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, nil, domain.TaskSummary{}, err
		}
		return nil, nil, domain.TaskSummary{}, domain.ErrInternal(err)
	}
	return updated, all, summary, nil
}

// Move reparents or reorders a task node while preventing cycles and depth > MaxTaskDepth.
func (s *Service) Move(userID, cardID, taskID string, newParentID *string, position int) (*domain.TaskNode, []*domain.TaskNode, domain.TaskSummary, error) {
	var moved *domain.TaskNode
	var all []*domain.TaskNode
	var summary domain.TaskSummary

	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		node, _ := findNodeWithDepth(c.Tasks, taskID, 1)
		if node == nil {
			return domain.ErrNotFound("Tarea no encontrada")
		}

		subHeight := subtreeHeight(node)
		var targetParent *domain.TaskNode
		var targetParentID *string

		if newParentID != nil && *newParentID != "" {
			pid := *newParentID
			if pid == taskID || containsID(node.Children, pid) {
				return domain.ErrTaskCycle("No se puede mover una tarea dentro de sí misma o de sus subtareas")
			}
			var parentDepth int
			targetParent, parentDepth = findNodeWithDepth(c.Tasks, pid, 1)
			if targetParent == nil {
				return domain.ErrNotFound("Tarea padre destino no encontrada")
			}
			if parentDepth+subHeight > domain.MaxTaskDepth {
				return domain.ErrTaskCycle("El movimiento excede la profundidad máxima de 10 niveles")
			}
			targetParentID = &pid
		}

		detached, ok := detachNode(&c.Tasks, taskID)
		if !ok || detached == nil {
			return domain.ErrNotFound("Tarea no encontrada")
		}

		now := s.clock().UTC()
		detached.ParentID = targetParentID
		detached.UpdatedAt = now

		if targetParent == nil {
			pos := clamp(position, len(c.Tasks))
			c.Tasks = slices.Insert(c.Tasks, pos, detached)
			normalizePositions(c.Tasks)
		} else {
			pos := clamp(position, len(targetParent.Children))
			targetParent.Children = slices.Insert(targetParent.Children, pos, detached)
			normalizePositions(targetParent.Children)
		}

		c.UpdatedAt = now
		b.UpdatedAt = now
		c.Normalize(0)

		moved = cloneTaskNode(detached)
		all = cloneTaskSlice(c.Tasks)
		summary = c.TaskSummary
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, nil, domain.TaskSummary{}, err
		}
		return nil, nil, domain.TaskSummary{}, domain.ErrInternal(err)
	}
	return moved, all, summary, nil
}

// Delete atomically removes a task node and its entire subtree.
func (s *Service) Delete(userID, cardID, taskID string) ([]string, []*domain.TaskNode, domain.TaskSummary, error) {
	var deletedIDs []string
	var all []*domain.TaskNode
	var summary domain.TaskSummary

	err := s.store.Update(func(st *store.State) error {
		c, b, err := ownedCard(st, userID, cardID)
		if err != nil {
			return err
		}
		detached, ok := detachNode(&c.Tasks, taskID)
		if !ok || detached == nil {
			return domain.ErrNotFound("Tarea no encontrada")
		}
		deletedIDs = collectSubtreeIDs(detached)
		now := s.clock().UTC()
		c.UpdatedAt = now
		b.UpdatedAt = now
		c.Normalize(0)

		all = cloneTaskSlice(c.Tasks)
		summary = c.TaskSummary
		return nil
	})
	if err != nil {
		if _, ok := domain.AsAppError(err); ok {
			return nil, nil, domain.TaskSummary{}, err
		}
		return nil, nil, domain.TaskSummary{}, domain.ErrInternal(err)
	}
	return deletedIDs, all, summary, nil
}

func ownedCard(st *store.State, userID, cardID string) (*domain.Card, *domain.Board, error) {
	c, ok := st.Cards[cardID]
	if !ok || c == nil {
		return nil, nil, domain.ErrNotFound("Tarjeta no encontrada")
	}
	b, ok := st.Boards[c.BoardID]
	if !ok || b == nil || b.UserID != userID {
		return nil, nil, domain.ErrNotFound("Tarjeta no encontrada")
	}
	return c, b, nil
}

func findNodeWithDepth(nodes []*domain.TaskNode, id string, depth int) (*domain.TaskNode, int) {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if n.ID == id {
			return n, depth
		}
		if found, d := findNodeWithDepth(n.Children, id, depth+1); found != nil {
			return found, d
		}
	}
	return nil, 0
}

func containsID(nodes []*domain.TaskNode, id string) bool {
	found, _ := findNodeWithDepth(nodes, id, 1)
	return found != nil
}

func subtreeHeight(n *domain.TaskNode) int {
	if n == nil {
		return 0
	}
	maxChild := 0
	for _, ch := range n.Children {
		if h := subtreeHeight(ch); h > maxChild {
			maxChild = h
		}
	}
	return 1 + maxChild
}

func detachNode(list *[]*domain.TaskNode, id string) (*domain.TaskNode, bool) {
	items := *list
	for i, n := range items {
		if n == nil {
			continue
		}
		if n.ID == id {
			*list = slices.Delete(items, i, i+1)
			normalizePositions(*list)
			return n, true
		}
		if detached, ok := detachNode(&n.Children, id); ok {
			return detached, true
		}
	}
	return nil, false
}

func setDescendantsCompleted(nodes []*domain.TaskNode, completed bool, now time.Time) {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		n.Completed = completed
		n.UpdatedAt = now
		setDescendantsCompleted(n.Children, completed, now)
	}
}

func collectSubtreeIDs(n *domain.TaskNode) []string {
	if n == nil {
		return nil
	}
	ids := []string{n.ID}
	for _, ch := range n.Children {
		ids = append(ids, collectSubtreeIDs(ch)...)
	}
	return ids
}

func normalizePositions(nodes []*domain.TaskNode) {
	for i, n := range nodes {
		if n != nil {
			n.Position = i
		}
	}
}

func clamp(pos, max int) int {
	if pos < 0 {
		return 0
	}
	if pos > max {
		return max
	}
	return pos
}

func cloneTaskNode(n *domain.TaskNode) *domain.TaskNode {
	if n == nil {
		return nil
	}
	cp := *n
	if n.ParentID != nil {
		pid := *n.ParentID
		cp.ParentID = &pid
	}
	cp.Children = cloneTaskSlice(n.Children)
	return &cp
}

func cloneTaskSlice(nodes []*domain.TaskNode) []*domain.TaskNode {
	out := make([]*domain.TaskNode, 0, len(nodes))
	for _, n := range nodes {
		if n != nil {
			out = append(out, cloneTaskNode(n))
		}
	}
	return out
}
