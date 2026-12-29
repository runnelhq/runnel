// Package lru keeps the values of the keys used last, e.g. the answers of a lookup.
package lru

import "container/list"

// Cache keeps at most a fixed number of values; the one not used for the longest time
// goes first. It is not safe for concurrent use.
type Cache[V any] struct {
	size  int
	order *list.List // front: used last
	items map[string]*list.Element
}

type entry[V any] struct {
	key   string
	value V
}

// New returns a cache for size values; with 0 it keeps none.
func New[V any](size int) *Cache[V] {
	return &Cache[V]{size: size, order: list.New(), items: map[string]*list.Element{}}
}

// Get returns the value of key, which counts as used.
func (c *Cache[V]) Get(key string) (V, bool) {
	e, ok := c.items[key]
	if !ok {
		var none V
		return none, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*entry[V]).value, true
}

// Put keeps the value of key, instead of an earlier one.
func (c *Cache[V]) Put(key string, value V) {
	if c.size <= 0 {
		return
	}
	if e, ok := c.items[key]; ok {
		e.Value.(*entry[V]).value = value
		c.order.MoveToFront(e)
		return
	}
	if c.order.Len() >= c.size {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(*entry[V]).key)
	}
	c.items[key] = c.order.PushFront(&entry[V]{key: key, value: value})
}
