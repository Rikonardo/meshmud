package common

import "sync"

type RingBuffer[T any] struct {
	data  []T
	size  int
	pos   int
	cap   int
	mutex sync.RWMutex
}

func NewRingBuffer[T any](capacity int) *RingBuffer[T] {
	return &RingBuffer[T]{
		data: make([]T, capacity),
		cap:  capacity,
	}
}

func (rb *RingBuffer[T]) Add(item T) {
	rb.mutex.Lock()
	defer rb.mutex.Unlock()

	rb.data[rb.pos] = item
	rb.pos = (rb.pos + 1) % rb.cap
	if rb.size < rb.cap {
		rb.size++
	}
}

func (rb *RingBuffer[T]) GetAll() []T {
	rb.mutex.RLock()
	defer rb.mutex.RUnlock()

	result := make([]T, rb.size)
	for i := 0; i < rb.size; i++ {
		index := (rb.pos - rb.size + i + rb.cap) % rb.cap
		result[i] = rb.data[index]
	}

	return result
}

func (rb *RingBuffer[T]) GetLastN(n int) []T {
	rb.mutex.RLock()
	defer rb.mutex.RUnlock()

	if n > rb.size {
		n = rb.size
	}

	result := make([]T, n)
	for i := 0; i < n; i++ {
		index := (rb.pos - n + i + rb.cap) % rb.cap
		result[i] = rb.data[index]
	}

	return result
}

func (rb *RingBuffer[T]) Reset() {
	rb.mutex.Lock()
	defer rb.mutex.Unlock()

	rb.size = 0
	rb.pos = 0
}
