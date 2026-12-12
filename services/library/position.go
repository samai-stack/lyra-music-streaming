package main

// Дробные позиции в плейлисте (этап 6.2): чтобы вставить трек между 3 и 4,
// ему дают позицию 3,5, и остальные строки перенумеровывать не нужно.

// Between возвращает позицию между соседями. hasPrev/hasNext = false — край списка.
func Between(prev float64, hasPrev bool, next float64, hasNext bool) float64 {
	switch {
	case !hasPrev && !hasNext:
		return 1
	case !hasPrev:
		return next - 1
	case !hasNext:
		return prev + 1
	default:
		return (prev + next) / 2
	}
}

// NeedsRebalance — после многих вставок в одно место расстояние между соседями
// становится слишком малым для float64; тогда позиции переписываются заново.
func NeedsRebalance(prev, next float64) bool {
	return next-prev < 1e-9
}
