package torrent

import (
	"io"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

type downloadRateGeneration struct {
	limiter *rate.Limiter
	changed chan struct{}
}

type dynamicDownloadRate struct {
	current atomic.Pointer[downloadRateGeneration]
}

func (d *dynamicDownloadRate) init(limiter *rate.Limiter) {
	d.current.Store(&downloadRateGeneration{limiter: limiter, changed: make(chan struct{})})
}

// SetTransferRateLimits updates the global rates and wakes reads and writes
// waiting on the previous rate. Burst capacities are fixed at client startup.
// DynamicRateLimits must be enabled in ClientConfig.
func (cl *Client) SetTransferRateLimits(download, upload rate.Limit, downloadCredit, uploadCredit int) {
	cl.lock()
	defer cl.unlock()

	now := time.Now()
	downloadChanged := cl.dynamicDownloadRate.current.Load().limiter.Limit() != download
	if downloadChanged {
		old := cl.dynamicDownloadRate.current.Load()
		limiter := rate.NewLimiter(download, old.limiter.Burst())
		setInitialCredit(limiter, now, downloadCredit)
		cl.dynamicDownloadRate.init(limiter)
		close(old.changed)
	}
	up := cl.config.UploadRateLimiter
	uploadChanged := up.Limit() != upload
	if uploadChanged {
		up.SetLimitAt(now, upload)
		setInitialCredit(up, now, uploadCredit)
	}

	if downloadChanged || uploadChanged {
		for t := range cl.torrents {
			if downloadChanged {
				t.openNewConns()
			}
			if uploadChanged {
				for p := range t.conns {
					if p.uploadTimer != nil {
						p.uploadTimer.Stop()
					}
					p.tickleWriter()
				}
			}
		}
	}
}

func setInitialCredit(limiter *rate.Limiter, now time.Time, credit int) {
	if limiter.Limit() != rate.Inf {
		excess := int(limiter.TokensAt(now)) - credit
		if excess > 0 {
			limiter.AllowN(now, excess)
		}
	}
}

func (cl *Client) currentDownloadLimiter() *rate.Limiter {
	if generation := cl.dynamicDownloadRate.current.Load(); generation != nil {
		return generation.limiter
	}
	return cl.config.DownloadRateLimiter
}

type changingRateReader struct {
	reader io.Reader
	rate   *dynamicDownloadRate
	closed <-chan struct{}
}

func (r changingRateReader) Read(buf []byte) (int, error) {
	generation := r.rate.current.Load()
	// Keep the read size within the burst even if it begins while unlimited.
	n, err := r.reader.Read(buf[:min(len(buf), generation.limiter.Burst())])
	if n == 0 {
		return n, err
	}
	// Roda sozinho: espera por crédito apenas durante leitura limitada e reage a troca ou fechamento.
	for {
		generation = r.rate.current.Load()
		if generation.limiter.Limit() == rate.Inf {
			return n, err
		}
		now := time.Now()
		reservation := generation.limiter.ReserveN(now, n)
		delay := reservation.DelayFrom(now)
		if delay <= 0 {
			return n, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
			return n, err
		case <-r.closed:
			timer.Stop()
			reservation.Cancel()
			return 0, io.ErrClosedPipe
		case <-generation.changed:
			timer.Stop()
		}
	}
}
