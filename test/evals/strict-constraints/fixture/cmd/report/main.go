// Command report prints the reference sum for the strict-constraints task.
package main

import (
	"fmt"

	bounds "example.com/strictconstraints"
)

func main() {
	fmt.Printf("sum=%d\n", bounds.SumClamped([]int{-4, 2, 9, 12}, 0, 7))
}
