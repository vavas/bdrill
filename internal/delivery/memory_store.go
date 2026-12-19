package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

// MemoryStore is an in-memory Repository for unit tests.
type MemoryStore struct {
	mu         sync.Mutex
	deliveries map[string]*Delivery
	byOrder    map[string]string
	couriers   map[string]*Courier
	pending    map[string]CreateDeliveryRequest
	pendingSeq map[string]int64
	cancelled  map[string]struct{}
	outbox     []OutboxRow
	nextID     int64
	nextPend   int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		deliveries: make(map[string]*Delivery),
		byOrder:    make(map[string]string),
		couriers:   make(map[string]*Courier),
		pending:    make(map[string]CreateDeliveryRequest),
		pendingSeq: make(map[string]int64),
		cancelled:  make(map[string]struct{}),
	}
}

func isActiveStatus(status string) bool {
	switch status {
	case StatusAssigned, StatusPickedUp, StatusOutForDelivery:
		return true
	default:
		return false
	}
}

func (m *MemoryStore) CreateDeliveryWithOutbox(_ context.Context, d *Delivery, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createDeliveryLocked(d, env)
}

func (m *MemoryStore) createDeliveryLocked(d *Delivery, env EventEnvelope) error {
	if _, ok := m.deliveries[d.DeliveryID]; ok {
		return fmt.Errorf("duplicate delivery_id")
	}
	if _, ok := m.byOrder[d.OrderID]; ok {
		return fmt.Errorf("duplicate order_id delivery")
	}
	m.deliveries[d.DeliveryID] = cloneDelivery(d)
	m.byOrder[d.OrderID] = d.DeliveryID
	m.appendOutboxLocked(env, d.RestaurantID)
	return nil
}

func (m *MemoryStore) UpdateDeliveryWithOutboxIfStatus(_ context.Context, d *Delivery, env EventEnvelope, fromStatus string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.deliveries[d.DeliveryID]
	if !ok {
		return ErrNotFound
	}
	if cur.Status != fromStatus {
		return ErrConflict
	}
	m.deliveries[d.DeliveryID] = cloneDelivery(d)
	m.appendOutboxLocked(env, d.RestaurantID)
	return nil
}

func (m *MemoryStore) GetDelivery(_ context.Context, deliveryID string) (*Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.deliveries[deliveryID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneDelivery(d), nil
}

func (m *MemoryStore) GetDeliveryByOrder(_ context.Context, orderID string) (*Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byOrder[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneDelivery(m.deliveries[id]), nil
}

func (m *MemoryStore) HasActiveDeliveryForCourier(_ context.Context, courierID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hasActiveLocked(courierID), nil
}

func (m *MemoryStore) hasActiveLocked(courierID string) bool {
	for _, d := range m.deliveries {
		if d.CourierID == courierID && isActiveStatus(d.Status) {
			return true
		}
	}
	return false
}

func (m *MemoryStore) CreateCourier(_ context.Context, c *Courier) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.couriers[c.CourierID]; ok {
		return fmt.Errorf("duplicate courier_id")
	}
	m.couriers[c.CourierID] = cloneCourier(c)
	return nil
}

func (m *MemoryStore) GetCourier(_ context.Context, courierID string) (*Courier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.couriers[courierID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneCourier(c), nil
}

func (m *MemoryStore) ListCouriers(_ context.Context, tenantID, restaurantID, status string) ([]Courier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Courier
	for _, c := range m.couriers {
		if tenantID != "" && c.TenantID != tenantID {
			continue
		}
		if restaurantID != "" && c.RestaurantID != restaurantID {
			continue
		}
		if status != "" && c.Status != status {
			continue
		}
		out = append(out, *cloneCourier(c))
	}
	return out, nil
}

func (m *MemoryStore) UpdateCourier(_ context.Context, c *Courier) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.couriers[c.CourierID]; !ok {
		return ErrNotFound
	}
	m.couriers[c.CourierID] = cloneCourier(c)
	return nil
}

func (m *MemoryStore) ClaimCourierBusy(_ context.Context, courierID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.claimBusyLocked(courierID, now)
}

func (m *MemoryStore) claimBusyLocked(courierID string, now time.Time) error {
	c, ok := m.couriers[courierID]
	if !ok {
		return ErrNotFound
	}
	if c.Status != CourierAvailable {
		return ErrConflict
	}
	c.Status = CourierBusy
	c.UpdatedAt = now
	return nil
}

func (m *MemoryStore) ReleaseCourierIfIdle(_ context.Context, courierID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.releaseIfIdleLocked(courierID, now)
}

func (m *MemoryStore) releaseIfIdleLocked(courierID string, now time.Time) error {
	c, ok := m.couriers[courierID]
	if !ok {
		return ErrNotFound
	}
	if c.Status != CourierBusy {
		return nil
	}
	if m.hasActiveLocked(courierID) {
		return nil
	}
	c.Status = CourierAvailable
	c.UpdatedAt = now
	return nil
}

func (m *MemoryStore) PatchCourierIfIdle(_ context.Context, courierID, fromStatus string, next *Courier) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.couriers[courierID]
	if !ok {
		return ErrNotFound
	}
	if c.Status != fromStatus {
		return ErrConflict
	}
	if next.Status == CourierAvailable || next.Status == CourierOffline {
		if m.hasActiveLocked(courierID) {
			return fmt.Errorf("%w: courier has an active delivery", ErrConflict)
		}
	}
	m.couriers[courierID] = cloneCourier(next)
	return nil
}

func (m *MemoryStore) AssignCreateAtomic(_ context.Context, d *Delivery, courierID string, env EventEnvelope, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.claimBusyLocked(courierID, now); err != nil {
		return err
	}
	return m.createDeliveryLocked(d, env)
}

func (m *MemoryStore) AssignUpdateAtomic(_ context.Context, d *Delivery, fromStatus, newCourierID, prevCourierID string, env EventEnvelope, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.deliveries[d.DeliveryID]
	if !ok {
		return ErrNotFound
	}
	if cur.Status != fromStatus {
		return ErrConflict
	}
	if newCourierID != prevCourierID {
		if err := m.claimBusyLocked(newCourierID, now); err != nil {
			return err
		}
	}
	m.deliveries[d.DeliveryID] = cloneDelivery(d)
	m.appendOutboxLocked(env, d.RestaurantID)
	if prevCourierID != "" && prevCourierID != newCourierID {
		if err := m.releaseIfIdleLocked(prevCourierID, now); err != nil {
			return err
		}
	}
	return nil
}

func (m *MemoryStore) TerminateAndRelease(_ context.Context, d *Delivery, env EventEnvelope, fromStatus string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.deliveries[d.DeliveryID]
	if !ok {
		return ErrNotFound
	}
	if cur.Status != fromStatus {
		return ErrConflict
	}
	m.deliveries[d.DeliveryID] = cloneDelivery(d)
	m.appendOutboxLocked(env, d.RestaurantID)
	if d.CourierID != "" {
		if err := m.releaseIfIdleLocked(d.CourierID, now); err != nil {
			return err
		}
	}
	return nil
}

func (m *MemoryStore) ListUnpublishedOutbox(_ context.Context, limit int) ([]OutboxRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []OutboxRow
	for _, row := range m.outbox {
		if row.PublishedAt != nil {
			continue
		}
		out = append(out, row)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) UpsertPendingAssignment(_ context.Context, req CreateDeliveryRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.pendingSeq[req.OrderID]; !ok {
		m.nextPend++
		m.pendingSeq[req.OrderID] = m.nextPend
	}
	m.pending[req.OrderID] = req
	return nil
}

func (m *MemoryStore) DeletePendingAssignment(_ context.Context, orderID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, orderID)
	delete(m.pendingSeq, orderID)
	return nil
}

func (m *MemoryStore) ListPendingAssignments(_ context.Context, limit int) ([]CreateDeliveryRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	type item struct {
		seq int64
		req CreateDeliveryRequest
	}
	items := make([]item, 0, len(m.pending))
	for id, req := range m.pending {
		items = append(items, item{seq: m.pendingSeq[id], req: req})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].seq < items[j].seq })
	out := make([]CreateDeliveryRequest, 0, len(items))
	for _, it := range items {
		out = append(out, it.req)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) MarkOrderCancelled(_ context.Context, orderID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelled[orderID] = struct{}{}
	return nil
}

func (m *MemoryStore) IsOrderCancelled(_ context.Context, orderID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.cancelled[orderID]
	return ok, nil
}

func (m *MemoryStore) MarkOutboxPublished(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for i := range m.outbox {
		if m.outbox[i].ID == id {
			m.outbox[i].PublishedAt = &now
			return nil
		}
	}
	return ErrNotFound
}

// OutboxLen returns outbox size for tests.
func (m *MemoryStore) OutboxLen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.outbox)
}

func (m *MemoryStore) appendOutboxLocked(env EventEnvelope, restaurantID string) {
	payload, _ := json.Marshal(env)
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "delivery.events",
		PartitionKey: restaurantID,
		PayloadJSON:  payload,
		CreatedAt:    time.Now().UTC(),
	})
}

func cloneDelivery(d *Delivery) *Delivery {
	cp := *d
	return &cp
}

func cloneCourier(c *Courier) *Courier {
	cp := *c
	return &cp
}
