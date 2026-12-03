package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// ChunkDigest demonstrates a minimal concurrent worker pool in Go used in MeshMind docs.
func ChunkDigest(ctx context.Context, payloads [][]byte) []string {
	out := make([]string, len(payloads))
	type job struct {
		idx  int
		data []byte
	}
	jobs := make(chan job, len(payloads))
	done := make(chan struct{})

	workers := 4
	for w := 0; w < workers; w++ {
		go func() {
			for j := range jobs {
				sum := sha256.Sum256(j.data)
				out[j.idx] = hex.EncodeToString(sum[:8])
			}
			done <- struct{}{}
		}()
	}

	for i, p := range payloads {
		select {
		case <-ctx.Done():
			close(jobs)
			return out
		case jobs <- job{idx: i, data: p}:
		}
	}
	close(jobs)
	for w := 0; w < workers; w++ {
		<-done
	}
	return out
}
