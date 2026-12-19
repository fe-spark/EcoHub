package user

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync"
	"time"

	"gorm.io/gorm"
)

// GET_LOCK is connection scoped. Keep one connection for the whole operation,
// including session changes outside the SQL transaction.
func withViewerLock(conn *gorm.DB, name string, wait int, run func(*gorm.DB) error) error {
	if conn.Dialector.Name() != "mysql" {
		return run(conn)
	}
	return conn.Connection(func(c *gorm.DB) error {
		c = c.Session(&gorm.Session{NewDB: true})
		var acquired int
		const key = "CONCAT('eco:', LEFT(SHA2(DATABASE(),256),24), ':', ?)"
		if err := c.Raw("SELECT GET_LOCK("+key+", ?)", name, wait).Scan(&acquired).Error; err != nil {
			return err
		}
		if acquired != 1 {
			return errors.New("操作正在进行中，请稍后再试")
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := c.WithContext(ctx).Exec("SELECT RELEASE_LOCK("+key+")", name).Error; err != nil {
				if pinned, ok := c.Statement.ConnPool.(*sql.Conn); ok {
					_ = pinned.Raw(func(any) error { return driver.ErrBadConn })
				}
			}
		}()
		return run(c)
	})
}

var localAccountLocks [64]sync.Mutex

func withAccountLock(conn *gorm.DB, id uint, run func(*gorm.DB) error) error {
	if conn.Dialector.Name() != "mysql" {
		mu := &localAccountLocks[id%uint(len(localAccountLocks))]
		mu.Lock()
		defer mu.Unlock()
	}
	return withViewerLock(conn, fmt.Sprintf("user:%d", id), 5, run)
}
