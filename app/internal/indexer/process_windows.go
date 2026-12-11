package indexer

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PROC_THREAD_ATTRIBUTE_JOB_LIST attaches the process before any child code runs.
const procThreadAttributeJobList = 0x0002000d

type jobAccounting struct {
	TotalUserTime, TotalKernelTime, PeriodUserTime, PeriodKernelTime int64
	PageFaults, TotalProcesses, ActiveProcesses, TerminatedProcesses uint32
}

func startProcess(command *exec.Cmd) (*process, error) {
	if command == nil || command.Err != nil {
		return nil, errors.New("invalid MCP command")
	}
	job, err := newWindowsJob()
	if err != nil {
		return nil, err
	}
	child, err := startWindowsProcess(command, job)
	if err != nil {
		windows.CloseHandle(job)
	}
	return child, err
}

func newWindowsJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func startWindowsProcess(command *exec.Cmd, job windows.Handle) (*process, error) {
	input, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	output, stdout, err := os.Pipe()
	if err != nil {
		writer.Close()
		return nil, err
	}
	defer stdout.Close()
	errorOutput, stderr, err := os.Pipe()
	if err != nil {
		writer.Close()
		output.Close()
		return nil, err
	}
	defer stderr.Close()
	info, err := createWindowsProcess(command, job, input, stdout, stderr)
	if err != nil {
		writer.Close()
		output.Close()
		errorOutput.Close()
		return nil, err
	}
	windows.CloseHandle(info.Thread)
	child := &process{stdin: writer, stdout: output, exited: make(chan struct{}),
		terminate: func() { terminateWindowsJob(job) }}
	child.captureStderr(errorOutput, command.Stderr)
	go func() {
		windows.WaitForSingleObject(info.Process, windows.INFINITE)
		windows.CloseHandle(info.Process)
		close(child.exited)
	}()
	return child, nil
}

func terminateWindowsJob(job windows.Handle) {
	windows.TerminateJobObject(job, 1)
	defer windows.CloseHandle(job)
	// A parent exit alone does not prove npx's descendant tree has stopped.
	for {
		var accounting jobAccounting
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		if err != nil || accounting.ActiveProcesses == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func createWindowsProcess(command *exec.Cmd, job windows.Handle, input, output, stderr *os.File) (*windows.ProcessInformation, error) {
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return nil, err
	}
	defer attributes.Delete()
	handles := []windows.Handle{windows.Handle(input.Fd()), windows.Handle(output.Fd()), windows.Handle(stderr.Fd())}
	for _, handle := range handles {
		if err := windows.SetHandleInformation(handle, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return nil, err
		}
	}
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST,
		unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return nil, err
	}
	if err := attributes.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return nil, err
	}
	startup := windows.StartupInfoEx{
		StartupInfo: windows.StartupInfo{
			Cb: uint32(unsafe.Sizeof(windows.StartupInfoEx{})), Flags: windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW,
			ShowWindow: windows.SW_HIDE, StdInput: handles[0], StdOutput: handles[1], StdErr: handles[2],
		},
		ProcThreadAttributeList: attributes.List(),
	}
	return launchWindowsCommand(command, &startup)
}

func launchWindowsCommand(command *exec.Cmd, startup *windows.StartupInfoEx) (*windows.ProcessInformation, error) {
	application, err := windows.UTF16PtrFromString(command.Path)
	if err != nil {
		return nil, err
	}
	arguments, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(command.Args))
	if err != nil {
		return nil, err
	}
	var directory *uint16
	if command.Dir != "" {
		directory, err = windows.UTF16PtrFromString(command.Dir)
		if err != nil {
			return nil, err
		}
	}
	environment, err := windowsEnvironment(command.Environ())
	if err != nil {
		return nil, err
	}
	info := &windows.ProcessInformation{}
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT | windows.EXTENDED_STARTUPINFO_PRESENT)
	err = windows.CreateProcess(application, arguments, nil, nil, true, flags, &environment[0], directory, &startup.StartupInfo, info)
	runtime.KeepAlive(startup)
	runtime.KeepAlive(environment)
	return info, err
}

func windowsEnvironment(environment []string) ([]uint16, error) {
	for _, variable := range environment {
		if strings.ContainsRune(variable, 0) {
			return nil, errors.New("invalid process environment")
		}
	}
	return utf16.Encode([]rune(strings.Join(environment, "\x00") + "\x00\x00")), nil
}
