package transcoding

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestVODDemandNormalizesRegisteredClientIDs(t *testing.T) {
	now := time.Now()
	a := strings.Repeat("a", 129)
	b := strings.Repeat("b", 129)
	sess := &playbackSession{clients: map[string]clientLease{
		normalizeClientID(a): {seen: now},
		normalizeClientID(b): {seen: now},
	}}
	first := beginVODDemandLocked(context.Background(), sess, a, 1)
	second := beginVODDemandLocked(context.Background(), sess, b, 40)
	again := beginVODDemandLocked(context.Background(), sess, a, 60)
	anonymous := beginVODDemandLocked(context.Background(), sess, "", 0)
	if first.state == second.state || first.state != again.state {
		t.Fatal("normalized client IDs must retain independent demand ordering")
	}
	if first.clientID != normalizeClientID(a) || second.clientID != normalizeClientID(b) {
		t.Fatal("segment request did not use registered client key")
	}
	if anonymous.state == first.state || anonymous.state == second.state {
		t.Fatal("anonymous request should not be attributed to an arbitrary viewer")
	}
	for _, demand := range []*vodSegmentDemand{first, second, again, anonymous} {
		endVODDemandLocked(sess, demand)
	}
}

func TestVODDemandSurvivesLeaseExpiryUntilRequestsFinish(t *testing.T) {
	now := time.Now()
	sess := &playbackSession{
		clients: map[string]clientLease{
			"a": {seen: now.Add(-reconnectGrace - time.Second)},
			"b": {seen: now},
		},
		lastHeartbeat: now,
		lastActivity:  now,
	}
	old := beginVODDemandLocked(context.Background(), sess, "a", 1)
	old.state.lastRestart = old.order
	if sessionExpired(sess, now) {
		t.Fatal("the second live viewer must keep the session")
	}
	if _, ok := sess.clients["a"]; ok {
		t.Fatal("stale lease was not pruned")
	}
	if sess.vodDemands["a"] != old.state {
		t.Fatal("active request lost its ordering state")
	}

	// A heartbeat restores the lease while the old segment request still waits.
	sess.clients["a"] = clientLease{seen: now}
	newer := beginVODDemandLocked(context.Background(), sess, "a", 40)
	if newer.state != old.state {
		t.Fatal("reconnected viewer was assigned a different demand identity")
	}
	newer.state.lastRestart = newer.order
	if old.order >= old.state.lastRestart {
		t.Fatal("old request was not superseded")
	}
	endVODDemandLocked(sess, old)
	if sess.vodDemands["a"] != newer.state {
		t.Fatal("state was removed with another active request")
	}

	sess.clients["a"] = clientLease{seen: now.Add(-reconnectGrace - time.Second)}
	sessionExpired(sess, now)
	if sess.vodDemands["a"] != newer.state {
		t.Fatal("state removed before final request ended")
	}
	endVODDemandLocked(sess, newer)
	if _, ok := sess.vodDemands["a"]; ok {
		t.Fatal("state leaked after lease and requests ended")
	}
}

func TestVODDemandPrunesIdleExpiredLease(t *testing.T) {
	now := time.Now()
	sess := &playbackSession{clients: map[string]clientLease{
		"a": {seen: now.Add(-reconnectGrace - time.Second)},
		"b": {seen: now},
	}}
	demand := beginVODDemandLocked(context.Background(), sess, "a", 1)
	endVODDemandLocked(sess, demand)
	if sess.vodDemands["a"] == nil {
		t.Fatal("live lease lost its ordering state")
	}
	sessionExpired(sess, now)
	if _, ok := sess.vodDemands["a"]; ok {
		t.Fatal("idle expired state was not pruned")
	}
}
