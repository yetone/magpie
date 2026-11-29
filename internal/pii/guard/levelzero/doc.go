// Package levelzero runs a compiled OpenVINO graph on an Intel NPU
// through the system's Level Zero loader and the driver's
// ZE_extension_graph, with nothing extra to download: ze_loader.dll in
// System32 on Windows, with no cgo, and libze_loader.so.1 on Linux,
// opened with dlopen when the NPU is first asked for, so magpie starts
// the same on a computer without it. Everywhere else, and on a Linux
// build without cgo, there is no NPU and the encoder reads on the CPU.
package levelzero
