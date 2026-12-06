package config

const (
	// MysqlMaxOpenConns 本进程业务连接池大小。
	MysqlMaxOpenConns = 48
	// MysqlForegroundConns 留给前台搜索和管理接口的连接。
	// 写槽上限 = MysqlMaxOpenConns - MysqlForegroundConns（默认 16 路）。
	MysqlForegroundConns = 32
	// CollectWriteSlotMin 写并发下限。
	CollectWriteSlotMin = 2
	// CollectWriteQueueFactor 待写队列总上限相对写槽的倍数（含正在写库与排队等待）。
	CollectWriteQueueFactor = 2
)

// WriteSlotMax 同时写库事务数的上限，由连接池减去前台预留得出。
func WriteSlotMax() int {
	n := MysqlMaxOpenConns - MysqlForegroundConns
	if n < CollectWriteSlotMin {
		return CollectWriteSlotMin
	}
	return n
}

// WriteQueueMax 全局写库通道最大允许在途+排队页数，防止抓取快于入库时页面对象在内存中无限积压。
func WriteQueueMax() int {
	return WriteSlotMax() * CollectWriteQueueFactor
}

// PageWorkerLimit 当前单站页并发上限。
func PageWorkerLimit() int {
	if CollectPageWorkers > 0 {
		return CollectPageWorkers
	}
	return 1
}

// FetchInFlightLimit 当前全局取数在途上限。
func FetchInFlightLimit() int {
	if CollectFetchInFlight > 0 {
		return CollectFetchInFlight
	}
	return 1
}
