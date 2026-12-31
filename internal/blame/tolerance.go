package blame

// tolerance absorbs the error of binary fractions, which makes 2.30 - 1.30 less
// than 1. It is far below a cent and far below any threshold.
const tolerance = 1e-9

// reaches reports whether value is at least threshold.
func reaches(value, threshold float64) bool { return value >= threshold-tolerance }
