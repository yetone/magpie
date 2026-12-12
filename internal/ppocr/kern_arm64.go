package ppocr

//go:noescape
func kern4x16(a, b, c *float32, k, ldc int)

// NEON is in every arm64 CPU Go runs on.
func init() { kern = kernAsm }

// kernAsm is kern in assembly, its slices checked here.
func kernAsm(a, b, c []float32, k, ldc int) {
	if k == 0 {
		return
	}
	_ = a[mr*k-1]
	_ = b[nr*k-1]
	_ = c[(mr-1)*ldc+nr-1]
	kern4x16(&a[0], &b[0], &c[0], k, ldc)
}
