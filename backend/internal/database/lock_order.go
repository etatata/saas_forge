package database

import "fmt"

type LockLevel uint8

const (
	ProjectLock LockLevel = iota + 1
	QuoteLock
	WalletLock
	OrderLock
	ReservationLock
	AllocationLock
	TaskLock
)

type LockOrder struct {
	level LockLevel
	id    string
}

func (o *LockOrder) Check(level LockLevel, id string) error {
	if level < ProjectLock || level > TaskLock || id == "" {
		return fmt.Errorf("invalid lock identity")
	}
	if level < o.level || (level == o.level && id < o.id) {
		return fmt.Errorf("lock order violation: level %d after %d", level, o.level)
	}
	o.level = level
	o.id = id
	return nil
}
