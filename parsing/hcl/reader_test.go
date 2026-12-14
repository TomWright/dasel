package hcl_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

type readTestCase struct {
	in string
}

func (tc readTestCase) run(t *testing.T) {
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	in := []byte(tc.in)

	got, err := r.Read(in)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
		return
	}

	fmt.Println(got)
}

func TestHclReader_Read(t *testing.T) {
	t.Run("document a", readTestCase{
		in: `io_mode = "async"

service "http" "web_proxy" {
  listen_addr = "127.0.0.1:8080"

  process "main" {
    command = ["/usr/local/bin/awesome-app", "server"]
  }

  process "mgmt" {
    command = ["/usr/local/bin/awesome-app", "mgmt"]
  }
}`,
	}.run)
	t.Run("document b", readTestCase{
		in: `resource "aws_instance" "example" {
  # (resource configuration omitted for brevity)

  provisioner "local-exec" {
    command = "echo 'Hello World' >example.txt"
  }
  provisioner "file" {
    source      = "example.txt"
    destination = "/tmp/example.txt"
  }
  provisioner "remote-exec" {
    inline = [
      "sudo install-something -f /tmp/example.txt",
    ]
  }
}`,
	}.run)
	t.Run("document c", readTestCase{
		in: `image_id = "ami-123"
cluster_min_nodes = 2
cluster_decimal_nodes = 2.2
cluster_max_nodes = true
availability_zone_names = [
"us-east-1a",
"us-west-1c",
]
docker_ports = [{
internal = 8300
external = 8300
protocol = "tcp"
},
{
internal = 8301
external = 8301
protocol = "tcp"
}
]`,
	}.run)
}

// TestHclReader_Concurrent reads repeated blocks with one reader from several
// goroutines at once. Each block in the list must be its own value, so that
// assigning to one leaves the others alone.
func TestHclReader_Concurrent(t *testing.T) {
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	in := []byte(`x {
  a = 1
}
x {
  a = 2
}
`)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for range 20 {
		wg.Go(func() {
			errs <- readAndAssignFirstBlock(r, in)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// readAndAssignFirstBlock reads in, which holds two x blocks, sets the first
// to 1, and checks the second block is still there.
func readAndAssignFirstBlock(r parsing.Reader, in []byte) error {
	v, err := r.Read(in)
	if err != nil {
		return err
	}
	x, err := v.GetMapKey("x")
	if err != nil {
		return err
	}
	first, err := x.GetSliceIndex(0)
	if err != nil {
		return err
	}
	if err := first.Set(model.NewIntValue(1)); err != nil {
		return err
	}
	x, err = v.GetMapKey("x")
	if err != nil {
		return err
	}
	if n, err := x.SliceLen(); err != nil || n != 2 {
		return fmt.Errorf("expected x to hold 2 items, got %d: %v", n, err)
	}
	second, err := x.GetSliceIndex(1)
	if err != nil {
		return err
	}
	a, err := second.GetMapKey("a")
	if err != nil {
		return err
	}
	if got, err := a.IntValue(); err != nil || got != 2 {
		return fmt.Errorf("expected x[1].a to be 2, got %d: %v", got, err)
	}
	return nil
}
