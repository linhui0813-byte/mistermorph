package livesend

import (
	"context"
	"errors"
	"testing"
)

type scopedTestSender struct{ fakeSender }

func (s *scopedTestSender) Capture(_ context.Context, source, operation string) (ScopedSend, error) {
	if source != "heartbeat" || operation != "notice" {
		return nil, errors.New("scope denied")
	}
	return func(ctx context.Context, text string) error { return s.SendText(ctx, "original", text) }, nil
}

type postTestSender struct {
	fakeSender
	posts []string
}

func (*postTestSender) SupportsPosting() bool { return true }
func (s *postTestSender) CreatePost(_ context.Context, r PostRequest) (PostResult, error) {
	s.posts = append(s.posts, r.Text)
	return PostResult{}, nil
}
func TestScopedDeliveryNeverFallsBackToPublicPosting(t *testing.T) {
	private, public := new(scopedTestSender), new(postTestSender)
	defer Register("private", private)()
	defer Register("public", public)()
	ctx := context.Background()
	allowed := WithPostAuthorized(ctx)
	send, err := Capture(ctx, "private", "heartbeat", "notice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Capture(allowed, "private", "heartbeat", "other"); err == nil {
		t.Fatal("accepted wrong operation")
	}
	if _, err = Capture(allowed, "public", "heartbeat", "notice"); err == nil {
		t.Fatal("poster accepted private capture")
	}
	if _, err = PublishPost(ctx, "", PostRequest{Text: "denied"}); !errors.Is(err, ErrPostUnauthorized) {
		t.Fatal(err)
	}
	if _, err = PublishPost(allowed, "private", PostRequest{Text: "denied"}); !errors.Is(err, ErrPostingUnsupported) {
		t.Fatal(err)
	}
	stop := Register("private", public)
	defer stop()
	if err = send(allowed, "personal"); err != nil {
		t.Fatal(err)
	}
	if len(private.sent) != 1 || private.sent[0] != "original:personal" || len(public.sent) != 0 || len(public.posts) != 0 {
		t.Fatal("private delivery escaped original scope")
	}
	stop()
	if _, err = PublishPost(allowed, "", PostRequest{Text: "announcement"}); err != nil || len(public.posts) != 1 || public.posts[0] != "announcement" {
		t.Fatalf("authorized post: %v, %v", public.posts, err)
	}
}
