package fzf

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"

	"github.com/junegunn/fzf/src/util"
)

func assert(t *testing.T, cond bool, msg ...string) {
	if !cond {
		t.Error(msg)
	}
}

func randResult() Result {
	str := fmt.Sprintf("%d", rand.Uint32())
	chars := util.ToChars([]byte(str))
	chars.Index = rand.Int31()
	return Result{item: &Item{text: chars}}
}

func TestEmptyMerger(t *testing.T) {
	r := revision{}
	assert(t, EmptyMerger(r).Length() == 0, "Not empty")
	assert(t, EmptyMerger(r).count == 0, "Invalid count")
	assert(t, len(EmptyMerger(r).lists) == 0, "Invalid lists")
	assert(t, len(EmptyMerger(r).merged) == 0, "Invalid merged list")
}

func TestMergerSameItems(t *testing.T) {
	merger := func(indexes ...int32) *Merger {
		list := make([]Result, len(indexes))
		for i, index := range indexes {
			list[i].item = &Item{text: util.Chars{Index: index}}
		}
		return NewMerger(nil, [][]Result{list}, true, false, revision{}, 0, 3)
	}
	mg := merger(0, 1, 2)
	assert(t, mg.sameItems(merger(0, 1, 2)), "Copied items should compare equal")
	assert(t, !mg.sameItems(merger(0, 2, 1)), "Order changed")
	assert(t, !mg.sameItems(merger(0, 1)), "Count changed")
	reloaded := merger(0, 1, 2)
	reloaded.revision.bumpMajor()
	assert(t, !mg.sameItems(reloaded), "Reload reused item indexes")
}

func buildLists(partiallySorted bool) ([][]Result, []Result) {
	numLists := 4
	lists := make([][]Result, numLists)
	cnt := 0
	for i := range numLists {
		numResults := rand.Int() % 20
		cnt += numResults
		lists[i] = make([]Result, numResults)
		for j := range numResults {
			item := randResult()
			lists[i][j] = item
		}
		if partiallySorted {
			sort.Sort(ByRelevance(lists[i]))
		}
	}
	items := []Result{}
	for _, list := range lists {
		items = append(items, list...)
	}
	return lists, items
}

func TestMergerUnsorted(t *testing.T) {
	lists, _ := buildLists(false)

	// Sort each list by index to simulate real worker behavior
	// (workers process chunks in ascending order via nextChunk.Add(1))
	for _, list := range lists {
		sort.Slice(list, func(i, j int) bool {
			return list[i].item.Index() < list[j].item.Index()
		})
	}
	items := []Result{}
	for _, list := range lists {
		items = append(items, list...)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].item.Index() < items[j].item.Index()
	})
	cnt := len(items)

	// Not sorted: items in ascending index order
	mg := NewMerger(nil, lists, false, false, revision{}, 0, 0)
	assert(t, cnt == mg.Length(), "Invalid Length")
	for i := range cnt {
		assert(t, items[i] == mg.Get(i), "Invalid Get")
	}
}

func TestMergerSorted(t *testing.T) {
	lists, items := buildLists(true)
	cnt := len(items)

	// Sorted sorted order
	mg := NewMerger(nil, lists, true, false, revision{}, 0, 0)
	assert(t, cnt == mg.Length(), "Invalid Length")
	sort.Sort(ByRelevance(items))
	for i := range cnt {
		if items[i] != mg.Get(i) {
			t.Error("Not sorted", items[i], mg.Get(i))
		}
	}

	// Inverse order
	mg2 := NewMerger(nil, lists, true, false, revision{}, 0, 0)
	for i := cnt - 1; i >= 0; i-- {
		if items[i] != mg2.Get(i) {
			t.Error("Not sorted", items[i], mg2.Get(i))
		}
	}
}

func TestFindIndexOutsideSnapshot(t *testing.T) {
	chunk := &Chunk{count: 3}
	for i := range chunk.count {
		chunk.items[i].text.Index = int32(i + 10)
	}
	for _, tac := range []bool{false, true} {
		mg := PassMerger(&[]*Chunk{chunk}, tac, revision{}, 1)
		for _, index := range []int32{9, 10, 13, 14} {
			if got := mg.FindIndex(index); got != -1 {
				t.Errorf("tac=%t: FindIndex(%d) = %d, want -1", tac, index, got)
			}
		}
		for i := range mg.Length() {
			if got := mg.FindIndex(mg.Get(i).item.Index()); got != i {
				t.Errorf("tac=%t: got %d, want %d", tac, got, i)
			}
		}
	}
}

func BenchmarkFindExpiredIndex(b *testing.B) {
	lists := make([][]Result, 8)
	for i := range lists {
		lists[i] = make([]Result, 1000)
		for j := range lists[i] {
			lists[i][j].item = &Item{text: util.Chars{Index: int32(i*1000 + j + 1)}}
		}
	}
	b.ResetTimer()
	for range b.N {
		mg := NewMerger(nil, lists, true, false, revision{}, 1, 8001)
		if mg.FindIndex(0) != -1 {
			b.Fatal("found expired item")
		}
	}
}

func TestFindIndexAcrossWrap(t *testing.T) {
	const first int32 = 1<<31 - 1
	const second int32 = -1 << 31
	list := []Result{
		{item: &Item{text: util.Chars{Index: first}}},
		{item: &Item{text: util.Chars{Index: second}}},
	}
	mg := NewMerger(nil, [][]Result{list}, true, false, revision{}, first, second+1)
	if mg.FindIndex(first-1) != -1 || mg.FindIndex(second+1) != -1 || len(mg.merged) != 0 {
		t.Fatal("out-of-range lookups should not merge results")
	}
	if mg.FindIndex(first) != 0 || mg.FindIndex(second) != 1 {
		t.Fatal("lost an item across index wraparound")
	}
}
