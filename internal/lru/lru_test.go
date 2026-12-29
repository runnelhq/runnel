package lru

import "testing"

func TestCache(t *testing.T) {
	c := New[int](2)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Get("a")
	c.Put("c", 3) // b was used least
	if _, ok := c.Get("b"); ok {
		t.Error("b is still there")
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Errorf("a: %d %v", v, ok)
	}
	c.Put("a", 4) // replaces, and drops nothing
	if v, _ := c.Get("a"); v != 4 {
		t.Errorf("a: %d", v)
	}
	if v, ok := c.Get("c"); !ok || v != 3 {
		t.Errorf("c: %d %v", v, ok)
	}
	none := New[int](0)
	none.Put("a", 1)
	if _, ok := none.Get("a"); ok {
		t.Error("a cache of size 0 keeps values")
	}
}
