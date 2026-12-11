package internal

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestList_Links(t *testing.T) {
	ll := NewList[int]()
	tail := ll.PushFront(1)
	require.Same(t, &ll.root, tail.next)
	require.Same(t, &ll.root, tail.prev)
	head := ll.PushFront(2)
	require.Same(t, tail, head.next)
	require.Same(t, head, tail.prev)
}

func TestList_PushRemove(t *testing.T) {
	ll := NewList[int]()
	length := 10

	for i := 1; i <= length; i++ {
		ll.PushFront(i)
		require.Equal(t, ll.Len(), i)
	}

	for i := length; i >= 1; i-- {
		ll.Remove(ll.Back())
		require.Equal(t, ll.Len(), i-1)
	}
}

func TestList_MoveToFront(t *testing.T) {
	t.Run("single", func(t *testing.T) {
		ll := NewList[int]()
		e := ll.PushFront(0)
		require.Equal(t, e, ll.Back())

		ll.MoveToFront(e)
		require.Equal(t, e, ll.Back())
	})
	t.Run("multiple", func(t *testing.T) {
		ll := NewList[int]()
		e := ll.PushFront(0)
		ll.PushFront(1)
		require.Equal(t, e, ll.Back())

		ll.MoveToFront(e)
		require.NotEqual(t, e, ll.Back())
	})
}

func TestList_Back(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		ll := NewList[int]()
		e := ll.Back()
		require.Nil(t, e)
	})
	t.Run("not empty", func(t *testing.T) {
		ll := NewList[int]()
		e := ll.PushFront(1)
		ll.PushFront(2)
		require.Equal(t, e, ll.Back())
	})
}

func TestInit(t *testing.T) {
	ll := NewList[int]()

	ll.PushFront(1)
	require.Equal(t, ll.Len(), 1)

	ll.Init()
	require.Equal(t, ll.Len(), 0)
}
