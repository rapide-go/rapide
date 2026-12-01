package testkit_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/rapide-go/rapide"
	"github.com/rapide-go/rapide/auth"
	"github.com/rapide-go/rapide/mail"
	testkit "github.com/rapide-go/rapide/testing"
)

type testActor struct {
	Name string
}

func TestSuiteActingAsAndFakeMail(t *testing.T) {
	t.Parallel()

	fm := testkit.NewFakeMailer()
	fm.AssertNothingSent(t)

	r := rapide.NewRouter()
	r.Get("/me", func(w http.ResponseWriter, req *http.Request) error {
		u, ok := auth.FromContext[testActor](req.Context())
		if !ok {
			return rapide.ErrUnauthorized
		}
		_ = fm.Send(req.Context(), mail.Message{Subject: "Hi " + u.Name})
		return rapide.JSON(w, http.StatusOK, map[string]any{"name": u.Name})
	})

	// Unauthenticated -> 401
	testkit.New(t, r).Get("/me").AssertUnauthorized()

	// ActingAs -> 200 + mail captured by FakeMailer
	resp := testkit.New(t, r).
		ActingAs(testActor{Name: "Ada"}).
		Get("/me").
		AssertOk().
		AssertJSON(map[string]any{"name": "Ada"})

	got := resp.Decode[map[string]string]()
	if got["name"] != "Ada" {
		t.Fatalf("unexpected decoded: %+v", got)
	}
	fm.AssertSentCount(t, 1)
	if fm.Sent[0].Subject != "Hi Ada" {
		t.Fatalf("expected subject 'Hi Ada', got %q", fm.Sent[0].Subject)
	}

	// Clock travel
	clk := testkit.NewClock()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clk.Freeze(base)
	clk.Travel(2 * time.Hour)
	if !clk.Now().Equal(base.Add(2 * time.Hour)) {
		t.Fatalf("expected +2h, got %v", clk.Now())
	}
}
