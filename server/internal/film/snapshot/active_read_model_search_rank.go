package snapshot

import "sort"

// topKSearchMetas 从候选中选出按 better 排最前的 k 条并保持有序，避免对大集合做全量 sort.Slice。
func topKSearchMetas(cands []*FilmSearchMeta, k int, better func(a, b *FilmSearchMeta) bool) []*FilmSearchMeta {
	if k <= 0 || len(cands) == 0 {
		return nil
	}
	if len(cands) <= k {
		out := append([]*FilmSearchMeta(nil), cands...)
		sort.Slice(out, func(i, j int) bool { return better(out[i], out[j]) })
		return out
	}
	top := make([]*FilmSearchMeta, 0, k)
	for _, meta := range cands {
		top = pushBoundedTopMeta(top, meta, k, better)
	}
	sort.Slice(top, func(i, j int) bool { return better(top[i], top[j]) })
	return top
}

// pushBoundedTopMeta 用小顶堆（堆顶为当前最差元素）将 Top-K 内存与比较收敛在 O(N log K)。
func pushBoundedTopMeta(heap []*FilmSearchMeta, item *FilmSearchMeta, k int, better func(a, b *FilmSearchMeta) bool) []*FilmSearchMeta {
	if k <= 0 || item == nil {
		return heap
	}
	if len(heap) < k {
		heap = append(heap, item)
		i := len(heap) - 1
		for i > 0 {
			parent := (i - 1) / 2
			// 堆顶放更“差”的元素：若 parent 比 i 好，则把 i 往上换，保证 heap[0] 始终是最差元素。
			if !better(heap[parent], heap[i]) {
				break
			}
			heap[parent], heap[i] = heap[i], heap[parent]
			i = parent
		}
		return heap
	}
	if !better(item, heap[0]) {
		return heap
	}
	heap[0] = item
	n := len(heap)
	i := 0
	for {
		left := 2*i + 1
		if left >= n {
			break
		}
		worst := left
		if right := left + 1; right < n && better(heap[left], heap[right]) {
			worst = right
		}
		if !better(heap[i], heap[worst]) {
			break
		}
		heap[i], heap[worst] = heap[worst], heap[i]
		i = worst
	}
	return heap
}
