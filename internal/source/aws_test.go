package source

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
	"unicode/utf16"
)

// utf16BE encodes s as the dashboard serves it: UTF-16 big-endian with a byte order mark.
func utf16BE(s string) []byte {
	out := []byte{0xFE, 0xFF}
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.BigEndian.AppendUint16(out, u)
	}
	return out
}

const awsEvents = `[
	{"arn": "arn:aws:health:us-east-1::event/EC2/X/1", "date": "1772369485", "region_name": "N. Virginia",
	 "status": "2", "service_name": "Amazon EC2", "summary": " Increased API Error Rates ",
	 "impacted_services": {
		"lambda-us-east-1": {"service_name": "AWS Lambda", "current": "3"},
		"ec2-us-east-1": {"service_name": "Amazon EC2", "current": "2"},
		"s3-us-east-1": {"service_name": "Amazon S3", "current": "0"}},
	 "event_log": [{"timestamp": 1772370000, "message": " Errors are recovering. "}, {"timestamp": 1772369485, "message": "Investigating."}]},
	{"arn": "arn:aws:health:me-central-1::event/MULTIPLE_SERVICES/X/2", "date": "1772369000", "region_name": "UAE",
	 "status": "3", "service_name": "Multiple services", "summary": "Region Availability",
	 "impacted_services": {"rds-me-central-1": {"service_name": "Amazon RDS", "current": "3"}}},
	{"arn": "arn:aws:health:global::event/IAM/X/3", "date": "1772369000", "region_name": "Global",
	 "status": "1", "service_name": "AWS IAM", "summary": "Delayed propagation"},
	{"arn": "arn:aws:health:us-west-2::event/S3/X/4", "date": "1772369000", "status": "0", "summary": "Resolved"}
]`

func TestParseAWS(t *testing.T) {
	const base = "https://health.aws.amazon.com/health/status"
	r, err := parseAWS(utf16BE(awsEvents), base)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "AWS" || r.Indicator != Critical || r.Description != "Service Disruption" {
		t.Errorf("got %q %q %q", r.Name, r.Indicator, r.Description)
	}
	wantComponents := []Component{
		{"us-east-1 / Amazon EC2", "degraded_performance"},
		{"us-east-1 / AWS Lambda", "service_disruption"},
		{"me-central-1 / Amazon RDS", "service_disruption"},
		{"global / AWS IAM", "informational"},
	}
	if !reflect.DeepEqual(r.Components, wantComponents) {
		t.Errorf("components = %+v", r.Components)
	}
	want := []Incident{
		{
			ID: "arn:aws:health:us-east-1::event/EC2/X/1", Name: "N. Virginia: Increased API Error Rates", Status: "degraded",
			Impact: "major", URL: base, StartedAt: time.Unix(1772369485, 0), UpdatedAt: time.Unix(1772370000, 0),
			Update: "Errors are recovering.", Components: []string{"us-east-1 / Amazon EC2", "us-east-1 / AWS Lambda"},
		},
		{
			ID: "arn:aws:health:me-central-1::event/MULTIPLE_SERVICES/X/2", Name: "UAE: Region Availability", Status: "disrupted",
			Impact: "critical", URL: base, StartedAt: time.Unix(1772369000, 0), UpdatedAt: time.Unix(1772369000, 0),
			Components: []string{"me-central-1 / Amazon RDS"},
		},
		{
			ID: "arn:aws:health:global::event/IAM/X/3", Name: "Global: Delayed propagation", Status: "informational",
			Impact: "minor", URL: base, StartedAt: time.Unix(1772369000, 0), UpdatedAt: time.Unix(1772369000, 0),
			Components: []string{"global / AWS IAM"},
		},
	}
	if !reflect.DeepEqual(r.Incidents, want) {
		t.Errorf("incidents:\n got %+v\nwant %+v", r.Incidents, want)
	}

	// The North America filter leaves the us-east-1 and global events; the UAE one is hidden.
	f, err := NewFilter([]string{"us-*", "ca-*", "mx-*", "global"})
	if err != nil {
		t.Fatal(err)
	}
	na := f.Apply(r)
	if len(na.Incidents) != 2 || na.Hidden != 2 {
		t.Errorf("filtered: %d incidents, %d hidden", len(na.Incidents), na.Hidden)
	}
}

// TestParseAWSStartFromEventLog starts an event without a date at its earliest log entry.
func TestParseAWSStartFromEventLog(t *testing.T) {
	r, err := parseAWS([]byte(`[{"arn": "arn:aws:health:us-east-1::event/EC2/X/9", "status": "1",
		"event_log": [{"timestamp": 1772369600}, {"timestamp": 1772369500}]}]`), "https://health.aws.amazon.com")
	if err != nil || len(r.Incidents) != 1 {
		t.Fatalf("got %+v, %v", r, err)
	}
	if i := r.Incidents[0]; !i.StartedAt.Equal(time.Unix(1772369500, 0)) || !i.UpdatedAt.Equal(time.Unix(1772369600, 0)) {
		t.Errorf("started %v, updated %v", i.StartedAt, i.UpdatedAt)
	}
}

func TestParseAWSOperational(t *testing.T) {
	r, err := parseAWS([]byte(`[]`), "https://health.aws.amazon.com")
	if err != nil || r.Indicator != None || r.Description != "All Services Operating Normally" || r.Incidents != nil {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestAWSCheckAndDetect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != awsEventsPath {
			http.NotFound(w, r)
			return
		}
		w.Write(utf16BE(awsEvents))
	}))
	defer srv.Close()
	c := NewChecker(srv.Client(), time.Second, 0)
	if kind, err := c.Detect(context.Background(), srv.URL+"/health/status"); kind != "aws" || err != nil {
		t.Errorf("detect: %q, %v", kind, err)
	}
	s := c.CheckAll(context.Background(), []Entry{{Kind: "aws", URL: srv.URL + "/health/status"}})[0]
	if s.Error != "" || s.Indicator != Critical || len(s.Incidents) != 3 {
		t.Errorf("check: %+v", s)
	}
}
