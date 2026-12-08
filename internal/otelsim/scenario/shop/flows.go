package shop

import (
	"fmt"
	"time"

	"oteloscope/internal/otelsim/otlp"
	"oteloscope/internal/otelsim/sim"
)

type flow struct {
	name   string
	weight float64
	run    func(w *World, t *sim.Trace)
}

var flows = []flow{
	{"browse", 40, (*World).flowBrowse},
	{"search", 12, (*World).flowSearch},
	{"cart", 16, (*World).flowCart},
	{"login", 8, (*World).flowLogin},
	{"order-status", 7, (*World).flowOrderStatus},
	{"checkout", 17, (*World).flowCheckout},
}

var skus = []string{"AP-1042", "EL-2291", "HM-0733", "TY-5510", "EL-7714", "AP-3308", "HM-9120"}
var categories = []string{"apparel", "electronics", "home", "toys"}

// Trace generates one random user request (or cascade) and emits it, ending at now.
func (w *World) Trace(now time.Time) {
	w.now = now
	ws := make([]float64, len(flows))
	for i, f := range flows {
		ws[i] = f.weight
	}
	t := sim.NewTrace(w.rng)
	flows[sim.Weighted(w.rng, ws)].run(w, t)
	w.em.Emit(t, now)
}

var agents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36",
	"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_6) Gecko/20100101 Firefox/133.0",
	"NimbusShop/7.3 (Android 15; Pixel 9)",
}

// front starts a storefront SSR request that calls the edge gateway.
func (w *World) front(t *sim.Trace, method, page, api string) (root *sim.Span, gw *hop, uid string) {
	uid = w.userID()
	root = t.Root(w.S.Storefront.Pick(w.rng), method+" "+page, otlp.KindServer).Set(
		otlp.Str("http.request.method", method), otlp.Str("http.route", page), otlp.Str("url.path", page),
		otlp.Str("user_agent.original", sim.Pick(w.rng, agents)), otlp.Str("client.address", fmt.Sprintf("%d.%d.%d.%d", 80+w.rng.IntN(120), w.rng.IntN(250), w.rng.IntN(250), 1+w.rng.IntN(250))),
		otlp.Str("enduser.id", uid))
	root.Work(sim.Dur(w.rng, ms(1.5), 0.4))
	gw = w.rpc(root, w.S.Gateway, method, api)
	gw.server.Set(otlp.Str("enduser.id", uid))
	gw.server.Work(sim.Dur(w.rng, ms(0.8), 0.4))
	return
}

// finishFront closes the gateway hop and the storefront root span.
func (w *World) finishFront(root *sim.Span, gw *hop, render time.Duration) {
	gw.done()
	root.Work(render)
	code := gw.code
	if code >= 500 {
		code = 502
	}
	root.Set(otlp.Int("http.response.status_code", int64(code)))
	if code >= 500 {
		root.Fail("502", "bad gateway")
	}
	root.End()
}

// gate applies the gateway rate limiter (rarely trips).
func (w *World) gate(gw *hop) bool {
	if sim.Chance(w.rng, 0.004) {
		gw.code = 429
		gw.server.Log("WARN", "rate limit exceeded", otlp.Str("limit.bucket", "ip"))
		return true
	}
	return false
}

// authenticate validates the bearer token through auth-service (Redis session, Postgres fallback).
func (w *World) authenticate(gw *hop, uid string) bool {
	a := w.rpc(gw.server, w.S.Auth, "POST", "/v1/tokens/introspect")
	a.server.Work(ms(0.6))
	if !w.cache(a.server, "GET", "session:"+uid) {
		w.sql(a.server, "SELECT", "sessions", "SELECT user_id, scopes, expires_at FROM sessions WHERE token_hash = $1", ms(2.2))
		w.cache(a.server, "SET", "session:"+uid)
	}
	a.server.Work(ms(0.4))
	if sim.Chance(w.rng, 0.02) {
		a.code, gw.code = 401, 401
		a.server.Log("WARN", "token expired", otlp.Str("enduser.id", uid))
		a.done()
		return false
	}
	a.done()
	return true
}

func (w *World) flowBrowse(t *sim.Trace) {
	root, gw, _ := w.front(t, "GET", "/products/{slug}", "/api/v1/products/{id}")
	if w.gate(gw) {
		w.finishFront(root, gw, ms(1))
		return
	}
	sku := sim.Pick(w.rng, skus)
	cat := w.rpc(gw.server, w.S.Catalog, "GET", "/v1/products/{id}")
	cat.server.Set(otlp.Str("product.sku", sku))
	cat.server.Work(ms(1.1))
	if !w.cache(cat.server, "GET", "product:"+sku) {
		c := w.sql(cat.server, "SELECT", "products", "SELECT p.id, p.title, p.price_cents, i.stock FROM products p JOIN inventory i USING (sku) WHERE p.sku = $1", ms(3.2))
		if c.Failed() {
			cat.code = 500
		}
		w.cache(cat.server, "SET", "product:"+sku)
	}
	cat.server.Work(ms(0.7))
	reco := w.rpc(gw.server, w.S.Reco, "GET", "/v1/recommendations")
	reco.server.Work(ms(2))
	m := reco.server.Child(reco.server.In, "model.rank", otlp.KindInternal).Set(otlp.Str("model.name", "two-tower-v7"), otlp.Int("candidates", 200))
	m.Work(sim.Dur(w.rng, ms(24), 0.4)).End()
	w.cache(reco.server, "GET", "reco:"+sku)
	reco.detach()
	cat.done()
	gw.server.Join(reco.client)
	if cat.code >= 500 {
		gw.code = 502
	}
	w.finishFront(root, gw, sim.Dur(w.rng, ms(12), 0.4))
}

func (w *World) flowSearch(t *sim.Trace) {
	root, gw, _ := w.front(t, "GET", "/search", "/api/v1/search")
	if w.gate(gw) {
		w.finishFront(root, gw, ms(1))
		return
	}
	q := sim.Pick(w.rng, []string{"running shoes", "usb-c hub", "oak desk", "lego technic", "winter jacket", "espresso grinder"})
	cat := w.rpc(gw.server, w.S.Catalog, "GET", "/v1/search")
	cat.server.Set(otlp.Str("search.query", q))
	if !w.cache(cat.server, "GET", "search:"+q) {
		c := w.sql(cat.server, "SELECT", "products", "SELECT id, title, ts_rank(search_vec, plainto_tsquery($1)) AS r FROM products WHERE search_vec @@ plainto_tsquery($1) ORDER BY r DESC LIMIT 24", ms(14))
		if c.Failed() {
			cat.code = 500
		}
		w.cache(cat.server, "SET", "search:"+q)
	}
	cat.server.Work(ms(1.5))
	cat.done()
	if cat.code >= 500 {
		gw.code = 502
	}
	w.finishFront(root, gw, sim.Dur(w.rng, ms(9), 0.4))
}

func (w *World) flowCart(t *sim.Trace) {
	root, gw, uid := w.front(t, "POST", "/cart/items", "/api/v1/cart/items")
	if w.gate(gw) || !w.authenticate(gw, uid) {
		w.finishFront(root, gw, ms(1))
		return
	}
	sku := sim.Pick(w.rng, skus)
	cart := w.rpc(gw.server, w.S.Cart, "POST", "/v1/carts/{id}/items")
	cart.server.Set(otlp.Str("product.sku", sku))
	inv := w.rpc(cart.server, w.S.Inventory, "GET", "/v1/stock/{sku}")
	if !w.cache(inv.server, "GET", "stock:"+sku) {
		w.sql(inv.server, "SELECT", "inventory", "SELECT stock - reserved AS available FROM inventory WHERE sku = $1", ms(2.4))
		w.cache(inv.server, "SET", "stock:"+sku)
	}
	inv.done()
	w.cache(cart.server, "HSET", "cart:"+uid)
	if sim.Chance(w.rng, 0.15) {
		w.sql(cart.server, "INSERT", "cart_events", "INSERT INTO cart_events (user_id, sku, qty, at) VALUES ($1, $2, $3, now())", ms(2))
	}
	w.meter.Observe(cart.server.In, mCartAdds, 1, otlp.Str("product.category", sim.Pick(w.rng, categories)))
	cart.done()
	w.finishFront(root, gw, ms(3))
}

func (w *World) flowLogin(t *sim.Trace) {
	root, gw, uid := w.front(t, "POST", "/login", "/api/v1/login")
	if w.gate(gw) {
		w.finishFront(root, gw, ms(1))
		return
	}
	a := w.rpc(gw.server, w.S.Auth, "POST", "/v1/login")
	w.sql(a.server, "SELECT", "users", "SELECT id, password_hash, mfa_enabled FROM users WHERE email = $1", ms(2.5))
	b := a.server.Child(a.server.In, "bcrypt.compare", otlp.KindInternal).Set(otlp.Int("bcrypt.cost", 12))
	b.Work(sim.Dur(w.rng, ms(95), 0.15)).End()
	if sim.Chance(w.rng, 0.06) {
		a.code, gw.code = 401, 401
		a.server.Log("WARN", "login failed: invalid credentials", otlp.Str("enduser.id", uid))
	} else {
		w.cache(a.server, "SET", "session:"+uid)
		a.server.Log("INFO", "login succeeded", otlp.Str("enduser.id", uid))
	}
	a.done()
	w.finishFront(root, gw, ms(4))
}

func (w *World) flowOrderStatus(t *sim.Trace) {
	root, gw, uid := w.front(t, "GET", "/account/orders/{id}", "/api/v1/orders/{id}")
	if w.gate(gw) || !w.authenticate(gw, uid) {
		w.finishFront(root, gw, ms(1))
		return
	}
	o := w.rpc(gw.server, w.S.Order, "GET", "/v1/orders/{id}")
	c := w.sql(o.server, "SELECT", "orders", "SELECT o.*, json_agg(i.*) AS items FROM orders o JOIN order_items i ON i.order_id = o.id WHERE o.id = $1 GROUP BY o.id", ms(4.5))
	if c.Failed() {
		o.code = 500
	}
	o.done()
	if o.code >= 500 {
		gw.code = 502
	}
	w.finishFront(root, gw, ms(8))
}

// charge calls the payment provider with up to three attempts. It reports success and a decline reason.
func (w *World) charge(pay *hop, amount float64) (bool, string) {
	for attempt := 1; attempt <= 3; attempt++ {
		code, d := 200, sim.Dur(w.rng, ms(230), 0.35)
		reason := ""
		switch {
		case w.Active(incPSPOutage) && sim.Chance(w.rng, 0.5):
			code, d = 503, sim.Dur(w.rng, ms(1500), 0.3)
			reason = "provider_unavailable"
		case sim.Chance(w.rng, 0.04):
			code, reason = 402, sim.Pick(w.rng, []string{"card_declined", "insufficient_funds", "expired_card"})
		}
		h := w.rpc(pay.server, w.S.PSP, "POST", "/v1/charges")
		h.server.Set(otlp.Int("charge.attempt", int64(attempt)), otlp.Float("charge.amount", amount))
		h.server.Work(d)
		h.code = code
		h.done()
		if code == 200 {
			return true, ""
		}
		if code == 402 {
			return false, reason
		}
		pay.server.Log("WARN", fmt.Sprintf("psp charge failed (attempt %d/3): HTTP %d", attempt, code), otlp.Int("http.response.status_code", int64(code)))
		pay.server.Work(ms(120 * float64(attempt)))
	}
	return false, "provider_unavailable"
}

func (w *World) flowCheckout(t *sim.Trace) {
	root, gw, uid := w.front(t, "POST", "/checkout", "/api/v1/checkout")
	if w.gate(gw) || !w.authenticate(gw, uid) {
		w.finishFront(root, gw, ms(1))
		return
	}
	ord := w.rpc(gw.server, w.S.Order, "POST", "/v1/orders")
	o := ord.server
	items := 1 + w.rng.IntN(5)
	total := float64(int((8+w.rng.ExpFloat64()*70)*100)) / 100
	method := sim.Pick(w.rng, []string{"card", "card", "card", "paypal", "sepa", "klarna"})
	country := sim.Pick(w.rng, []string{"DE", "DE", "DE", "AT", "NL", "FR", "PL", "SE"})
	w.orderSeq++
	orderID := fmt.Sprintf("ord_%d", w.orderSeq)
	o.Set(otlp.Str("order.id", orderID), otlp.Int("order.items", int64(items)), otlp.Float("order.total", total), otlp.Str("enduser.id", uid))
	o.Log("INFO", "creating order", otlp.Str("order.id", orderID), otlp.Float("order.total", total))

	bail := func(code int, sev, why string) {
		o.Log(sev, why, otlp.Str("order.id", orderID))
		ord.code, gw.code = code, code
		ord.done()
		w.finishFront(root, gw, ms(2))
	}

	cart := w.rpc(o, w.S.Cart, "GET", "/v1/carts/{id}")
	w.cache(cart.server, "HGETALL", "cart:"+uid)
	cart.done()

	inv := w.rpc(o, w.S.Inventory, "POST", "/v1/reservations")
	sku := sim.Pick(w.rng, skus)
	inv.server.Set(otlp.Str("product.sku", sku))
	ic := w.sql(inv.server, "UPDATE", "inventory", "UPDATE inventory SET reserved = reserved + $1 WHERE sku = $2 AND stock - reserved >= $1", ms(5.5))
	switch {
	case ic.Failed():
		inv.code = 500
	case sim.Chance(w.rng, 0.03):
		inv.code = 409
		inv.server.Log("WARN", "insufficient stock", otlp.Str("product.sku", sku))
	}
	inv.done()
	if inv.code == 409 {
		bail(409, "WARN", "order rejected: out of stock")
		return
	} else if inv.code >= 500 {
		bail(502, "ERROR", "inventory reservation failed")
		return
	}

	fr := w.rpc(o, w.S.Fraud, "POST", "/v1/score")
	w.cache(fr.server, "HGETALL", "features:"+uid)
	m := fr.server.Child(fr.server.In, "model.predict", otlp.KindInternal).Set(otlp.Str("model.name", "gbdt-fraud-v12"))
	m.Work(sim.Dur(w.rng, ms(32), 0.3)).End()
	score := w.rng.Float64() * w.rng.Float64() * 0.8
	if sim.Chance(w.rng, 0.015) {
		score = 0.93 + w.rng.Float64()*0.07
	}
	fr.server.Set(otlp.Float("fraud.score", score))
	w.meter.Observe(fr.server.In, mFraud, score)
	fr.done()
	if score > 0.92 {
		w.meter.Observe(o.In, mDeclined, 1, otlp.Str("reason", "fraud_suspected"))
		o.Log("WARN", "order blocked by fraud check", otlp.Float("fraud.score", score))
		bail(403, "WARN", "fraud_suspected")
		return
	}

	pay := w.rpc(o, w.S.Payment, "POST", "/v1/payments")
	pay.server.Set(otlp.Str("payment.method", method), otlp.Float("payment.amount", total), otlp.Str("payment.currency", "EUR"))
	ok, reason := w.charge(pay, total)
	if ok {
		w.sql(pay.server, "INSERT", "payments", "INSERT INTO payments (order_id, provider_ref, amount_cents, status) VALUES ($1, $2, $3, 'captured')", ms(3.4))
	} else {
		pay.code = 402
		if reason == "provider_unavailable" {
			pay.code = 503
		}
		w.meter.Observe(pay.server.In, mDeclined, 1, otlp.Str("reason", reason))
	}
	pay.done()
	if !ok {
		rel := w.rpc(o, w.S.Inventory, "DELETE", "/v1/reservations/{id}")
		w.sql(rel.server, "UPDATE", "inventory", "UPDATE inventory SET reserved = reserved - $1 WHERE sku = $2", ms(4))
		rel.done()
		bail(pay.code, "WARN", "payment failed: "+reason)
		return
	}

	tx := o.Child(o.In, "order.persist", otlp.KindInternal)
	failed := w.sql(tx, "INSERT", "orders", "INSERT INTO orders (id, user_id, total_cents, currency, status) VALUES ($1, $2, $3, 'EUR', 'paid') RETURNING id", ms(3.8)).Failed()
	failed = w.sql(tx, "INSERT", "order_items", "INSERT INTO order_items (order_id, sku, qty, price_cents) SELECT $1, * FROM unnest($2::text[], $3::int[], $4::int[])", ms(4.5)).Failed() || failed
	failed = w.sql(tx, "COMMIT", "", "COMMIT", ms(2.2)).Failed() || failed
	if failed {
		tx.Fail("TransactionError", "could not persist order").End()
		o.Log("ERROR", "payment captured but order not persisted, refunding", otlp.Str("order.id", orderID))
		ref := w.rpc(o, w.S.Payment, "POST", "/v1/refunds")
		w.sql(ref.server, "UPDATE", "payments", "UPDATE payments SET status = 'refund_pending' WHERE order_id = $1", ms(3))
		ref.done()
		bail(500, "ERROR", "order persistence failed")
		return
	}
	tx.End()

	w.meter.Observe(o.In, mOrders, 1, otlp.Str("payment.method", method), otlp.Str("country", country))
	w.meter.Observe(o.In, mOrderValue, total, otlp.Str("payment.method", method))
	o.Log("INFO", "order placed", otlp.Str("order.id", orderID), otlp.Str("payment.method", method), otlp.Str("country", country))
	m1 := w.publish(o, topics[0].name)
	ord.code = 201
	ord.done()
	gw.code = 201
	w.finishFront(root, gw, ms(6))
	w.orderConsumers(m1, orderID, country)
}

// orderConsumers fans the order-created event out to the four Pulsar subscriptions.
func (w *World) orderConsumers(m *msg, orderID, country string) {
	ship := w.deliver(m, "shipping", w.S.Shipping)
	ship.Set(otlp.Str("order.id", orderID))
	ship.Log("INFO", "creating shipment", otlp.Str("order.id", orderID), otlp.Str("country", country))
	w.sql(ship, "INSERT", "shipments", "INSERT INTO shipments (order_id, carrier, status) VALUES ($1, 'dhl', 'label_pending')", ms(4))
	code := 201
	if sim.Chance(w.rng, 0.03) {
		code = 502
		ship.Log("WARN", "carrier api error, will retry", otlp.Int("http.response.status_code", 502))
	}
	w.external(ship, "dhl-api", "api-eu.dhl.example", "POST", "/v2/labels", sim.Dur(w.rng, ms(190), 0.4), code)
	m2 := w.publish(ship, topics[1].name)
	ship.Detach()
	shipped := w.deliver(m2, "notify-shipped", w.S.Notify)
	shipped.Log("INFO", "sending shipping notification", otlp.Str("order.id", orderID))
	w.external(shipped, "mailgun", "api.eu.mailgun.example", "POST", "/v3/messages", sim.Dur(w.rng, ms(85), 0.4), 200)
	w.sql(shipped, "UPDATE", "notifications", "UPDATE notifications SET status = 'sent', sent_at = now() WHERE order_id = $1 AND kind = 'shipped'", ms(2.5))
	shipped.Detach()

	conf := w.deliver(m, "notify-confirmation", w.S.Notify)
	conf.Log("INFO", "sending order confirmation", otlp.Str("order.id", orderID))
	mc := 200
	if sim.Chance(w.rng, 0.03) {
		mc = 429
		conf.Log("WARN", "email provider rate limited, backing off", otlp.Int("http.response.status_code", 429))
	}
	w.external(conf, "mailgun", "api.eu.mailgun.example", "POST", "/v3/messages", sim.Dur(w.rng, ms(80), 0.4), mc)
	w.sql(conf, "INSERT", "notifications", "INSERT INTO notifications (order_id, kind, status) VALUES ($1, 'confirmation', 'sent')", ms(2.5))
	conf.Detach()

	etl := w.deliver(m, "analytics", w.S.ETL)
	b := etl.Child(etl.In, "etl.transform", otlp.KindInternal).Set(otlp.Int("etl.batch_size", int64(50+w.rng.IntN(200))))
	b.Work(sim.Dur(w.rng, ms(14), 0.4)).End()
	w.sql(etl, "INSERT", "order_events", "COPY analytics.order_events (order_id, ts, country, total_cents, payload) FROM STDIN (FORMAT binary)", ms(22))
	etl.Detach()

	iv := w.deliver(m, "inventory-commit", w.S.Inventory)
	w.sql(iv, "UPDATE", "inventory", "UPDATE inventory SET stock = stock - $1, reserved = reserved - $1 WHERE sku = $2", ms(6))
	iv.Detach()
}

// Cron runs one background job (autovacuum, ETL rollup, stock reconciliation).
func (w *World) Cron(now time.Time) {
	w.now = now
	t := sim.NewTrace(w.rng)
	switch w.rng.IntN(3) {
	case 0:
		in := w.S.PG.Instances[0]
		tbl := sim.Pick(w.rng, []string{"orders", "order_items", "inventory", "payments"})
		v := t.Root(in, "autovacuum shop."+tbl, otlp.KindInternal).Set(otlp.Str("db.system.name", "postgresql"), otlp.Str("db.collection.name", tbl))
		v.Work(sim.Dur(w.rng, ms(900), 0.5))
		v.Log("INFO", fmt.Sprintf("automatic vacuum of table \"shop.public.%s\": index scans: 1, pages: 0 removed, tuples: %d removed", tbl, 200+w.rng.IntN(9000)))
		v.End()
	case 1:
		in := w.S.ETL.Pick(w.rng)
		r := t.Root(in, "etl.hourly-rollup", otlp.KindInternal).Set(otlp.Str("schedule", "*/15 * * * *"))
		r.Log("INFO", "starting rollup")
		w.sql(r, "SELECT", "order_events", "SELECT date_trunc('hour', ts) AS h, country, count(*), sum(total_cents) FROM analytics.order_events WHERE ts > now() - interval '1 hour' GROUP BY 1, 2", ms(650))
		w.sql(r, "INSERT", "rollups", "INSERT INTO analytics.rollups SELECT * FROM tmp_rollup ON CONFLICT (h, country) DO UPDATE SET n = EXCLUDED.n", ms(30))
		r.Log("INFO", "rollup finished")
		r.End()
	default:
		in := w.S.Inventory.Pick(w.rng)
		r := t.Root(in, "inventory.reconcile", otlp.KindInternal).Set(otlp.Str("schedule", "*/5 * * * *"))
		w.sql(r, "SELECT", "inventory", "SELECT sku, stock, reserved FROM inventory WHERE updated_at > now() - interval '10 minutes'", ms(120))
		inv := w.rpc(r, w.S.Catalog, "POST", "/v1/cache/invalidate")
		w.cache(inv.server, "DEL", "product:*")
		inv.done()
		r.Log("INFO", "reconciliation done")
		r.End()
	}
	w.em.Emit(t, now)
}
