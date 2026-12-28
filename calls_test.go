package main

import (
	"context"
	"testing"
)

func TestCallSites(t *testing.T) {
	a, rs := fixture(t)
	r := rs[2]
	put(t, r.dir+"/caller.go", `package shop
// Lookup() is a sample
func Lookup[T any](k T){}
var initial = Lookup(0)
func(s *Service) Process(){
  f:=s.Lookup
  println("Lookup()")
  go s.Lookup(1)
  defer Lookup[string]("key")
  _ = f
}
`)
	got, err := a.find(context.Background(), search{Mode: "calls", Q: "Lookup", Current: r, Repos: []repo{r}})
	if err != nil || len(got.Items) != 3 {
		t.Fatal(got, err)
	}
	for i, line := range []int{4, 8, 9} {
		h := got.Items[i]
		if h.Line != line || h.Path != "caller.go" || h.Kind != "call" || i > 0 && h.Name != "Service.Process" {
			t.Fatal(h)
		}
	}
	if got.Items[1].Text != "go s.Lookup(1)" {
		t.Fatal(got)
	}
	put(t, r.dir+"/caller_test.go", "package shop\nfunc TestLookup(){Lookup(3)}")
	for skip, want := range map[bool]int{false: 4, true: 3} {
		result, err := a.find(context.Background(), search{Mode: "calls", Q: "Lookup", Current: r, Repos: []repo{r}, SkipTests: skip})
		if err != nil || len(result.Items) != want {
			t.Fatal(skip, result, err)
		}
	}
}
