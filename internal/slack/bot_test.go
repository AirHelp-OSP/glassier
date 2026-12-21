package slack

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	slackapi "github.com/slack-go/slack"
)

var _ = Describe("Slack client", func() {
	It("retries a rate-limited call after Retry-After", func() {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"channel":"D1","ts":"1.0"}`))
		}))
		defer srv.Close()

		client := newSlackClient("xoxb-test", slackapi.OptionAPIURL(srv.URL+"/"))
		_, _, err := client.PostMessage("U1", slackapi.MsgOptionText("hi", false))

		Expect(err).NotTo(HaveOccurred())
		Expect(calls.Load()).To(Equal(int32(2)))
	})
})
