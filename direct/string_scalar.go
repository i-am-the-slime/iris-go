//go:build !(goexperiment.simd && arm64)

package direct

func scalarValueSum(points []int) (total int, scalar bool) {
	return scalarScalarValueSum(points)
}
