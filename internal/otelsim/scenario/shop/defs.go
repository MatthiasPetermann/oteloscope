package shop

import "oteloscope/internal/otelsim/sim"

var secBounds = []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10}
var eurBounds = []float64{10, 25, 50, 100, 250, 500, 1000, 2500}

func d(name, unit, desc, scope string, k sim.Kind) *sim.Def {
	return &sim.Def{Name: name, Unit: unit, Desc: desc, Scope: scope, Kind: k}
}

func gaugeInt(name, unit, desc, scope string) *sim.Def {
	x := d(name, unit, desc, scope, sim.Gauge)
	x.Int = true
	return x
}

func counter(name, unit, desc, scope string, delta bool) *sim.Def {
	x := d(name, unit, desc, scope, sim.Counter)
	x.Int, x.Delta = true, delta
	return x
}

func hist(name, unit, desc, scope string, bounds []float64, delta bool) *sim.Def {
	x := d(name, unit, desc, scope, sim.Hist)
	x.Bounds, x.Delta = bounds, delta
	return x
}

var (
	// derived from spans
	mHTTPServer = hist("http.server.request.duration", "s", "Duration of HTTP server requests.", "otelsim.http", secBounds, false)
	mHTTPClient = hist("http.client.request.duration", "s", "Duration of outbound HTTP requests.", "otelsim.http", secBounds, false)
	mDBClient   = d("db.client.operation.duration", "s", "Duration of database client operations.", "otelsim.db", sim.ExpHist)
	mMsgPublish = hist("messaging.client.operation.duration", "s", "Duration of messaging operations.", "otelsim.pulsar", secBounds, true)
	mMsgProcess = hist("messaging.process.duration", "s", "Duration of processing a received message.", "otelsim.pulsar", secBounds, true)

	// runtimes
	mGoroutines = gaugeInt("process.runtime.go.goroutines", "{goroutine}", "Number of live goroutines.", "runtime.go")
	mGoHeap     = gaugeInt("process.runtime.go.mem.heap_alloc", "By", "Bytes of allocated heap objects.", "runtime.go")
	mGoGCGoal   = gaugeInt("process.runtime.go.gc.goal", "By", "Heap size target of the next GC cycle.", "runtime.go")
	mGoGCPause  = d("process.runtime.go.gc.pause", "s", "Stop-the-world GC pause quantiles.", "runtime.go", sim.Summary)
	mCPU        = d("process.cpu.utilization", "1", "CPU utilisation of the process.", "runtime.process", sim.Gauge)
	mRSS        = gaugeInt("process.memory.usage", "By", "Resident memory of the process.", "runtime.process")
	mJVMMem     = gaugeInt("jvm.memory.used", "By", "Measure of memory used.", "runtime.jvm")
	mJVMThreads = gaugeInt("jvm.thread.count", "{thread}", "Number of executing platform threads.", "runtime.jvm")
	mJVMGC      = hist("jvm.gc.duration", "s", "Duration of JVM garbage collection actions.", "runtime.jvm", []float64{0.01, 0.05, 0.1, 0.5, 1, 5}, true)
	mPyGC       = counter("process.runtime.cpython.gc_count", "{collection}", "Garbage collection counts by generation.", "runtime.cpython", false)
	mPyCPU      = d("process.runtime.cpython.cpu_time", "s", "CPU time by mode.", "runtime.cpython", sim.Counter)
	mNodeLoop   = d("nodejs.eventloop.delay.p99", "s", "Event loop delay, 99th percentile.", "runtime.nodejs", sim.Gauge)
	mNodeHeap   = gaugeInt("v8js.memory.heap.used", "By", "Used V8 heap.", "runtime.nodejs")

	// postgresql
	mPGBackends = gaugeInt("postgresql.backends", "{connection}", "Number of backends.", "postgresql")
	mPGMaxConn  = gaugeInt("postgresql.connection.max", "{connection}", "Configured maximum connections.", "postgresql")
	mPGSize     = gaugeInt("postgresql.db_size", "By", "Database size on disk.", "postgresql")
	mPGCommits  = counter("postgresql.commits", "{commit}", "Committed transactions.", "postgresql", false)
	mPGRollback = counter("postgresql.rollbacks", "{rollback}", "Rolled back transactions.", "postgresql", false)
	mPGDead     = counter("postgresql.deadlocks", "{deadlock}", "Detected deadlocks.", "postgresql", false)
	mPGBlocks   = counter("postgresql.blocks_read", "{block}", "Blocks read by source.", "postgresql", false)
	mPGLocks    = gaugeInt("postgresql.locks", "{lock}", "Locks held by mode.", "postgresql")
	mPGLag      = gaugeInt("postgresql.replication.data_delay", "By", "Replica lag in bytes.", "postgresql")
	mPGHit      = d("postgresql.buffer.hit_ratio", "1", "Share of block reads served from shared buffers.", "postgresql", sim.Gauge)

	// pulsar
	mPulsarBacklog = gaugeInt("pulsar.subscription.backlog", "{message}", "Messages waiting in a subscription.", "pulsar.broker")
	mPulsarIn      = counter("pulsar.messages.in", "{message}", "Messages published.", "pulsar.broker", true)
	mPulsarOut     = counter("pulsar.messages.out", "{message}", "Messages dispatched to consumers.", "pulsar.broker", true)
	mPulsarRateIn  = d("pulsar.topic.rate_in", "{message}/s", "Publish rate by topic.", "pulsar.broker", sim.Gauge)
	mPulsarStore   = gaugeInt("pulsar.storage.size", "By", "Managed ledger storage per topic.", "pulsar.broker")
	mPulsarConsum  = gaugeInt("pulsar.consumers", "{consumer}", "Connected consumers per subscription.", "pulsar.broker")
	mBookie        = d("pulsar.bookie.add_entry.latency", "s", "BookKeeper add-entry latency.", "pulsar.broker", sim.ExpHist)

	// redis
	mRedisHits   = counter("redis.keyspace.hits", "{hit}", "Successful key lookups.", "redis", false)
	mRedisMisses = counter("redis.keyspace.misses", "{miss}", "Failed key lookups.", "redis", false)
	mRedisMem    = gaugeInt("redis.memory.used", "By", "Memory used by Redis.", "redis")
	mRedisClient = gaugeInt("redis.clients.connected", "{client}", "Connected clients.", "redis")
	mRedisKeys   = gaugeInt("redis.db.keys", "{key}", "Keys in database 0.", "redis")

	// business
	mOrders     = counter("shop.orders.placed", "{order}", "Orders placed.", "shop.business", false)
	mOrderValue = hist("shop.order.value", "EUR", "Order value.", "shop.business", eurBounds, false)
	mDeclined   = counter("shop.payments.declined", "{payment}", "Declined or failed payments.", "shop.business", false)
	mFraud      = d("shop.fraud.score", "1", "Fraud model score distribution.", "shop.business", sim.ExpHist)
	mStock      = gaugeInt("shop.inventory.stock", "{item}", "Items in stock by category.", "shop.business")
	mCartAdds   = counter("shop.cart.items_added", "{item}", "Items added to carts.", "shop.business", true)
)
