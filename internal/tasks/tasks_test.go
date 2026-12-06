package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func fixtureRef() Reference {
	return Reference{Environment: "testing", System: "fixture", Origin: "https://fixture.example", Capability: "voice", ID: "1"}
}
func TestWaitCompletesAndPreservesReferenceOnTimeout(t *testing.T) {
	ref := fixtureRef()
	calls := 0
	fetch := func(context.Context, Reference) (Task, error) {
		calls++
		state := "running"
		if calls == 2 {
			state = "succeeded"
		}
		return Task{Ref: ref.Encode(), ID: ref.ID, Status: state}, nil
	}
	got, err := Wait(context.Background(), ref, time.Second, time.Millisecond, fetch, nil)
	if err != nil || got.Status != "succeeded" || calls != 2 {
		t.Fatalf("%+v %v calls=%d", got, err, calls)
	}
	fetch = func(context.Context, Reference) (Task, error) {
		return Task{Ref: ref.Encode(), ID: ref.ID, Status: "running"}, nil
	}
	got, err = Wait(context.Background(), ref, 5*time.Millisecond, time.Millisecond, fetch, nil)
	if core.Classify(err).Type != "timeout" || got.Ref != ref.Encode() || got.Status != "running" {
		t.Fatalf("%+v %v", got, err)
	}
}
func TestUnknownStateAndAuthorizationNeverLoop(t *testing.T) {
	for _, state := range []string{"unknown", "failed", "cancelled", "expired"} {
		calls := 0
		_, err := Wait(context.Background(), fixtureRef(), time.Second, time.Millisecond, func(context.Context, Reference) (Task, error) { calls++; return Task{Status: state}, nil }, nil)
		if err == nil || calls != 1 {
			t.Fatal(state, calls, err)
		}
	}
	calls := 0
	_, err := Wait(context.Background(), fixtureRef(), time.Second, time.Millisecond, func(context.Context, Reference) (Task, error) {
		calls++
		return Task{}, core.Fail("authorization", "revoked")
	}, nil)
	if core.Classify(err).Type != "authorization" || calls != 1 {
		t.Fatal(err, calls)
	}
}
func TestRateLimitWaitHonorsDelayAndCanBeInterrupted(t *testing.T) {
	calls := 0
	_, err := Wait(context.Background(), fixtureRef(), 10*time.Millisecond, time.Millisecond, func(context.Context, Reference) (Task, error) {
		calls++
		return Task{}, &core.Error{Type: "rate_limit", Retryable: true, RetryAfter: 2}
	}, nil)
	if core.Classify(err).Type != "timeout" || calls != 1 {
		t.Fatal(err, calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Wait(ctx, fixtureRef(), time.Second, time.Millisecond, func(ctx context.Context, _ Reference) (Task, error) { return Task{}, ctx.Err() }, nil)
	if core.Classify(err).Type != "interrupted" {
		t.Fatal(err)
	}
}
func TestReferenceAndIndex(t *testing.T) {
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	r := fixtureRef()
	parsed, err := Decode(r.Encode())
	if err != nil || parsed.Origin != r.Origin {
		t.Fatal(err)
	}
	if err = Save(r); err != nil {
		t.Fatal(err)
	}
	if err = Save(r); err != nil {
		t.Fatal(err)
	}
	items, err := List("testing")
	if err != nil || len(items) != 1 {
		t.Fatal(err, len(items))
	}
	other, _ := List("production")
	if len(other) != 0 {
		t.Fatal("environment leak")
	}
}

func TestRetiredCreateReferenceRejected(t *testing.T) {
	r := Reference{Environment: "testing", System: "idea", Origin: "https://old.example", Capability: "inspiration", ID: "original-task"}
	if _, err := Decode(r.Encode()); err == nil {
		t.Fatal("retired task reference accepted")
	}
	r.System = "create"
	if _, err := Decode(r.Encode()); err != nil {
		t.Fatal(err)
	}
}
