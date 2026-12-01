package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func getProcessHandle(pid int) (windows.Handle, error) {
	return windows.OpenProcess(windows.PROCESS_VM_READ, false, uint32(pid))
}

func findProcessId(name string) (int, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)

	var process windows.ProcessEntry32
	process.Size = uint32(unsafe.Sizeof(process))

	for {
		if windows.Process32Next(snapshot, &process) != nil {
			break
		}
		if windows.UTF16ToString(process.ExeFile[:]) == name {
			return int(process.ProcessID), nil
		}
	}
	return 0, fmt.Errorf("module not found")
}

func getModuleBaseAddress(pid int, moduleName string) (uintptr, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE, uint32(pid))
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)

	var me32 windows.ModuleEntry32
	me32.Size = uint32(unsafe.Sizeof(me32))

	if windows.Module32First(snapshot, &me32) != nil {
		return 0, fmt.Errorf("Module32First failed")
	}

	for {
		if strings.EqualFold(windows.UTF16ToString(me32.Module[:]), moduleName) {
			return uintptr(me32.ModBaseAddr), nil
		}
		if windows.Module32Next(snapshot, &me32) != nil {
			break
		}
	}

	return 0, fmt.Errorf("module not found")
}

func read(process windows.Handle, address uintptr, value any) error {
	if address == 0 || value == nil {
		return fmt.Errorf("invalid address or nil target")
	}
	t := reflect.TypeOf(value)
	if t.Kind() != reflect.Pointer {
		return fmt.Errorf("target must be a pointer")
	}
	elem := t.Elem()
	size := int(elem.Size())
	if size == 0 {
		return fmt.Errorf("zero-sized target type")
	}

	buffer := make([]byte, size)
	var bytesRead uintptr
	err := windows.ReadProcessMemory(process, address, &buffer[0], uintptr(size), &bytesRead)
	if err != nil {
		return err
	}
	if bytesRead != uintptr(size) {
		return fmt.Errorf("read %d bytes, expected %d", bytesRead, size)
	}

	switch v := value.(type) {
	case *bool:
		*v = buffer[0] != 0
	case *int32:
		*v = int32(binary.LittleEndian.Uint32(buffer))
	case *uint32:
		*v = binary.LittleEndian.Uint32(buffer)
	case *float32:
		*v = math.Float32frombits(binary.LittleEndian.Uint32(buffer))
	case *int64:
		*v = int64(binary.LittleEndian.Uint64(buffer))
	case *uint64:
		*v = binary.LittleEndian.Uint64(buffer)
	case *float64:
		*v = math.Float64frombits(binary.LittleEndian.Uint64(buffer))
	case *uintptr:
		*v = uintptr(binary.LittleEndian.Uint64(buffer))
	case *string:
		if idx := bytes.IndexByte(buffer, 0); idx >= 0 {
			*v = string(buffer[:idx])
		} else {
			*v = string(buffer)
		}
	case *Vector2:
		v.X = math.Float32frombits(binary.LittleEndian.Uint32(buffer[0:4]))
		v.Y = math.Float32frombits(binary.LittleEndian.Uint32(buffer[4:8]))
	case *Vector3:
		v.X = math.Float32frombits(binary.LittleEndian.Uint32(buffer[0:4]))
		v.Y = math.Float32frombits(binary.LittleEndian.Uint32(buffer[4:8]))
		v.Z = math.Float32frombits(binary.LittleEndian.Uint32(buffer[8:12]))
	case *Matrix:
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				offset := (i*4 + j) * 4
				v[i][j] = math.Float32frombits(binary.LittleEndian.Uint32(buffer[offset : offset+4]))
			}
		}
	default:
		return binary.Read(bytes.NewReader(buffer), binary.LittleEndian, value)
	}
	return nil
}
