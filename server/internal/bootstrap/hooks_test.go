package bootstrap

import (
	"sync"
	"testing"
	"time"

	"server/internal/collect"
	filmsnapshot "server/internal/film/snapshot"
)

func TestSearchDoneListener_DoesNotDeadlockWithCollectLifecycle(t *testing.T) {
	Wire()
	t.Cleanup(func() {
		homeSyncTimerMu.Lock()
		if homeSyncTimer != nil {
			homeSyncTimer.Stop()
			homeSyncTimer = nil
		}
		homeSyncTimerMu.Unlock()
		filmsnapshot.NotifySearchIndexProgress(0, 0, "idle")
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				filmsnapshot.NotifySearchIndexProgress(10, 10, "done")
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				_ = collect.IsCollecting()
				_ = filmsnapshot.SearchRebuildScheduled()
			}
		}()
		wg.Wait()
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("检索完成监听回调与采集状态查询发生死锁或阻塞")
	}
}
