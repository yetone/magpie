//go:build (windows || (linux && cgo)) && (amd64 || arm64)

package levelzero

import (
	"testing"
	"unsafe"
)

// The sizes and offsets of the C types each Go struct stands for, from
// ze_api.h v1.21-r1.21.26 (oneapi-src/level-zero, include/ze_api.h) and
// ze_graph_ext.h 1.21 (intel/level-zero-npu-extensions) compiled with
// sizeof and offsetof on LP64; Windows' LLP64 lays them out the same,
// since none has a long. A Go struct shorter than its C type would let the
// driver write past it.
func TestStructsMatchLevelZeroHeaders(t *testing.T) {
	type field struct {
		name      string
		got, want uintptr
	}
	var (
		idt zeInitDriverTypeDesc
		dp  zeDriverProperties
		ext zeDriverExtProps
		dev zeDeviceProperties
		ctx zeContextDesc
		qg  zeCommandQueueGroupProperties
		qd  zeCommandQueueDesc
		ld  zeCommandListDesc
		hm  zeHostMemAllocDesc
		dgp zeDeviceGraphProperties
		gd  zeGraphDesc
		gp  zeGraphProperties
		ap  zeGraphArgumentProperties
		ddi zeGraphDDI
	)
	for _, f := range []field{
		{"ze_init_driver_type_desc_t", unsafe.Sizeof(idt), 24},
		{"ze_init_driver_type_desc_t.pNext", unsafe.Offsetof(idt.pNext), 8},
		{"ze_init_driver_type_desc_t.flags", unsafe.Offsetof(idt.flags), 16},
		{"ze_driver_properties_t", unsafe.Sizeof(dp), 40},
		{"ze_driver_properties_t.uuid", unsafe.Offsetof(dp.uuid), 16},
		{"ze_driver_properties_t.driverVersion", unsafe.Offsetof(dp.driverVersion), 32},
		{"ze_driver_extension_properties_t", unsafe.Sizeof(ext), 260},
		{"ze_driver_extension_properties_t.version", unsafe.Offsetof(ext.version), 256},
		{"ze_device_properties_t", unsafe.Sizeof(dev), 368},
		{"ze_device_properties_t.type", unsafe.Offsetof(dev.dtype), 16},
		{"ze_device_properties_t.deviceId", unsafe.Offsetof(dev.deviceID), 24},
		{"ze_device_properties_t.maxMemAllocSize", unsafe.Offsetof(dev.maxMemAllocSize), 40},
		{"ze_device_properties_t.timerResolution", unsafe.Offsetof(dev.timerResolution), 80},
		{"ze_device_properties_t.uuid", unsafe.Offsetof(dev.uuid), 96},
		{"ze_device_properties_t.name", unsafe.Offsetof(dev.name), 112},
		{"ze_context_desc_t", unsafe.Sizeof(ctx), 24},
		{"ze_context_desc_t.flags", unsafe.Offsetof(ctx.flags), 16},
		{"ze_command_queue_group_properties_t", unsafe.Sizeof(qg), 40},
		{"ze_command_queue_group_properties_t.flags", unsafe.Offsetof(qg.flags), 16},
		{"ze_command_queue_group_properties_t.maxMemoryFillPatternSize", unsafe.Offsetof(qg.maxMemoryFillPatternSize), 24},
		{"ze_command_queue_group_properties_t.numQueues", unsafe.Offsetof(qg.numQueues), 32},
		{"ze_command_queue_desc_t", unsafe.Sizeof(qd), 40},
		{"ze_command_queue_desc_t.ordinal", unsafe.Offsetof(qd.ordinal), 16},
		{"ze_command_queue_desc_t.index", unsafe.Offsetof(qd.index), 20},
		{"ze_command_queue_desc_t.flags", unsafe.Offsetof(qd.flags), 24},
		{"ze_command_queue_desc_t.mode", unsafe.Offsetof(qd.mode), 28},
		{"ze_command_queue_desc_t.priority", unsafe.Offsetof(qd.priority), 32},
		{"ze_command_list_desc_t", unsafe.Sizeof(ld), 24},
		{"ze_command_list_desc_t.commandQueueGroupOrdinal", unsafe.Offsetof(ld.ordinal), 16},
		{"ze_command_list_desc_t.flags", unsafe.Offsetof(ld.flags), 20},
		{"ze_host_mem_alloc_desc_t", unsafe.Sizeof(hm), 24},
		{"ze_host_mem_alloc_desc_t.flags", unsafe.Offsetof(hm.flags), 16},
		{"ze_device_graph_properties_t", unsafe.Sizeof(dgp), 32},
		{"ze_device_graph_properties_t.graphExtensionVersion", unsafe.Offsetof(dgp.graphExtensionVersion), 16},
		{"ze_device_graph_properties_t.compilerVersion", unsafe.Offsetof(dgp.compilerMajor), 20},
		{"ze_device_graph_properties_t.graphFormatsSupported", unsafe.Offsetof(dgp.graphFormatsSupported), 24},
		{"ze_device_graph_properties_t.maxOVOpsetVersionSupported", unsafe.Offsetof(dgp.maxOVOpsetVersionSupported), 28},
		{"ze_graph_desc_t", unsafe.Sizeof(gd), 48},
		{"ze_graph_desc_t.format", unsafe.Offsetof(gd.format), 16},
		{"ze_graph_desc_t.inputSize", unsafe.Offsetof(gd.inputSize), 24},
		{"ze_graph_desc_t.pInput", unsafe.Offsetof(gd.pInput), 32},
		{"ze_graph_desc_t.pBuildFlags", unsafe.Offsetof(gd.pBuildFlags), 40},
		{"ze_graph_properties_t", unsafe.Sizeof(gp), 24},
		{"ze_graph_properties_t.numGraphArgs", unsafe.Offsetof(gp.numGraphArgs), 16},
		{"ze_graph_argument_properties_t", unsafe.Sizeof(ap), 312},
		{"ze_graph_argument_properties_t.name", unsafe.Offsetof(ap.name), 16},
		{"ze_graph_argument_properties_t.type", unsafe.Offsetof(ap.argType), 272},
		{"ze_graph_argument_properties_t.dims", unsafe.Offsetof(ap.dims), 276},
		{"ze_graph_argument_properties_t.networkPrecision", unsafe.Offsetof(ap.networkPrecision), 296},
		{"ze_graph_argument_properties_t.devicePrecision", unsafe.Offsetof(ap.devicePrecision), 304},
		{"ze_graph_argument_properties_t.deviceLayout", unsafe.Offsetof(ap.deviceLayout), 308},
		// ze_graph_dditable_ext_t: the table magpie reads is 1.8's, and
		// later versions only append to it.
		{"ze_graph_dditable_ext_t.pfnDeviceGetGraphProperties", unsafe.Offsetof(ddi.pfnDeviceGetGraphProperties), 64},
		{"ze_graph_dditable_ext_t.pfnBuildLogGetString", unsafe.Offsetof(ddi.pfnBuildLogGetString), 120},
		{"ze_graph_dditable_ext_t.pfnGraphInitialize", unsafe.Offsetof(ddi.pfnGraphInitialize), 176},
	} {
		if f.got != f.want {
			t.Errorf("%s: %d in Go, %d in the header", f.name, f.got, f.want)
		}
	}
}

// With no loader, or one that has none of Level Zero's functions, there is
// no NPU and no error: the encoder reads on the CPU, as on a Mac.
func TestNoLoaderIsNoNPU(t *testing.T) {
	for name, sym := range map[string]func(string) uintptr{
		"no loader":       nil,
		"no ze functions": func(string) uintptr { return 0 },
	} {
		var d driverState
		probe(&d, sym)
		if d.found || d.err != nil {
			t.Errorf("%s: found %v, err %v; want no NPU and no error", name, d.found, d.err)
		}
	}
}

// Whatever this computer has, a probe that finds no NPU has no error.
func TestProbeWithoutNPUHasNoError(t *testing.T) {
	info, ok, err := Probe()
	if !ok && err != nil {
		t.Fatalf("no NPU, yet err %v", err)
	}
	t.Logf("NPU %v: %+v, err %v", ok, info, err)
}
