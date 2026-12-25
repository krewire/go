package storage

import (
	"strings"
	"testing"
	"time"
)

// TestPresignMatchesAWSExample checks the signer against the worked example
// in the AWS SigV4 query-string authentication docs.
func TestPresignMatchesAWSExample(t *testing.T) {
	s, err := NewS3Store(S3Config{Bucket: "examplebucket", AccessKeyID: "AKIAIOSFODNN7EXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.presign("test.txt", 86400*time.Second, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	want := "https://examplebucket.s3.amazonaws.com/test.txt?X-Amz-Algorithm=AWS4-HMAC-SHA256" +
		"&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request" +
		"&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host" +
		"&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if got != want {
		t.Fatalf("presigned URL\n got %s\nwant %s", got, want)
	}
	if strings.Contains(got, "wJalrXUtnFEMI") {
		t.Fatal("secret key leaked into URL")
	}
	for _, bad := range []string{"../x", "/abs", "a//b", ""} {
		if _, err := s.presign(bad, time.Hour, time.Now()); err == nil {
			t.Errorf("presigned invalid key %q", bad)
		}
	}
	if _, err := s.presign("a", 8*24*time.Hour, time.Now()); err == nil {
		t.Fatal("ttl above 7 days accepted")
	}
}
