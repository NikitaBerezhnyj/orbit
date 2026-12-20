package s3

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	awsAccess = "AKIAIOSFODNN7EXAMPLE"
	awsSecret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
)

func signature(t *testing.T, req *http.Request) string {
	t.Helper()
	_, after, ok := strings.Cut(req.Header.Get("Authorization"), "Signature=")
	if !ok {
		t.Fatal("no signature in Authorization header")
	}
	return after
}

// Examples from "Signature Calculations for the Authorization Header" in the AWS S3 documentation.
func TestSignAWSExamples(t *testing.T) {
	now := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)

	get, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	get.Header.Set("Range", "bytes=0-9")
	sign(get, emptyHash, awsAccess, awsSecret, "us-east-1", now)
	if got := get.Header.Get("Authorization"); !strings.Contains(got, "SignedHeaders=host;range;x-amz-content-sha256;x-amz-date") {
		t.Fatalf("signed headers: %s", got)
	}
	if got, want := signature(t, get), "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"; got != want {
		t.Fatalf("GET signature = %s, want %s", got, want)
	}

	put, _ := http.NewRequest("PUT", "https://examplebucket.s3.amazonaws.com/test$file.text", nil)
	put.Header.Set("Date", "Fri, 24 May 2013 00:00:00 GMT")
	put.Header.Set("X-Amz-Storage-Class", "REDUCED_REDUNDANCY")
	sign(put, "44ce7dd67c959e0d3524ffac1771dfbba87d2b6b4b4e99e42034a8b803f8b072", awsAccess, awsSecret, "us-east-1", now)
	if got, want := signature(t, put), "98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd"; got != want {
		t.Fatalf("PUT signature = %s, want %s", got, want)
	}
}

func TestEscape(t *testing.T) {
	if got, want := escape("a b/$é~", true), "a%20b/%24%C3%A9~"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got := escape("a/b", false); got != "a%2Fb" {
		t.Fatalf("got %s", got)
	}
}
