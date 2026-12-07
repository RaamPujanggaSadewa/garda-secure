package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// The write-once final proof pack (D-074) relies on the object store honouring
// If-None-Match: *. The unit tests use an in-memory fake, so this one talks to a
// real MinIO-compatible server. It runs where MINIO_TEST_ENDPOINT is set (CI starts the
// image the stack pins, see ci-backend.yml) and is skipped elsewhere.
func testClient(t *testing.T) *Client {
	t.Helper()
	endpoint := os.Getenv("MINIO_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("MINIO_TEST_ENDPOINT is not set: no object store to test against")
	}
	c, err := New(Options{Endpoint: endpoint, AccessKey: os.Getenv("MINIO_TEST_ACCESS_KEY"), SecretKey: os.Getenv("MINIO_TEST_SECRET_KEY")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func testBucket(t *testing.T, c *Client, versioned bool) string {
	t.Helper()
	bucket := fmt.Sprintf("packtest-%d", time.Now().UnixNano())
	if err := c.EnsureBuckets(context.Background(), []string{bucket}); err != nil {
		t.Fatal(err)
	}
	if versioned { // the backups bucket, where the packs live, is versioned
		if err := c.EnableVersioning(context.Background(), bucket); err != nil {
			t.Fatal(err)
		}
	}
	return bucket
}

func TestPutPackIsWriteOnceOnARealStore(t *testing.T) {
	c := testClient(t)
	ctx := context.Background()
	for _, versioned := range []bool{false, true} {
		t.Run(fmt.Sprintf("versioned=%v", versioned), func(t *testing.T) {
			bucket := testBucket(t, c, versioned)
			key := "proof-packs/site/2026-10.pdf"
			first, second := []byte("%PDF-1 signed pack"), []byte("%PDF-1 replaced?")

			if err := c.PutPack(ctx, bucket, key, first, "signed", "", false); err != nil {
				t.Fatalf("first write: %v", err)
			}
			if err := c.PutPack(ctx, bucket, key, second, "unsigned_tail", "", false); !errors.Is(err, ErrExists) {
				t.Fatalf("second write-once: %v, want ErrExists", err)
			}
			data, status, _, ok, err := c.GetPack(ctx, bucket, key, 1<<20)
			if err != nil || !ok || status != "signed" || !bytes.Equal(data, first) {
				t.Fatalf("after the refused write: %q %q %v %v, want the first pack untouched", data, status, ok, err)
			}

			// The open copy is replaced on purpose.
			open := "proof-packs/site/2026-10.open.pdf"
			if err := c.PutPack(ctx, bucket, open, first, "unsigned_tail", "", true); err != nil {
				t.Fatal(err)
			}
			if err := c.PutPack(ctx, bucket, open, second, "failed", "abc, +2", true); err != nil {
				t.Fatalf("replace: %v", err)
			}
			data, status, unpinned, ok, err := c.GetPack(ctx, bucket, open, 1<<20)
			if unpinned != "abc, +2" {
				t.Fatalf("unpinned keys not kept: %q", unpinned)
			}
			if err != nil || !ok || status != "failed" || !bytes.Equal(data, second) {
				t.Fatalf("after replace: %q %q %v %v", data, status, ok, err)
			}
			if _, _, _, ok, err := c.GetPack(ctx, bucket, "proof-packs/site/none.pdf", 1<<20); err != nil || ok {
				t.Fatalf("missing key: ok=%v err=%v", ok, err)
			}
		})
	}
}

// Two jobs racing to keep the final copy: exactly one wins.
func TestPutPackRaceHasOneWinner(t *testing.T) {
	c := testClient(t)
	bucket := testBucket(t, c, true)
	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = c.PutPack(context.Background(), bucket, "race.pdf", []byte(fmt.Sprintf("pack %d", i)), "signed", "", false)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrExists):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d writers won, want exactly 1", won)
	}
}
