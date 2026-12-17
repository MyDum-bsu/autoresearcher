"""Trusted Linux launcher, embedded in the Go binary. The only input is script bytes."""

import ctypes as c
import errno
import os
import resource
import site
import sys


class PathBeneath(c.Structure):
    _pack_ = 1
    _fields_ = [("allowed_access", c.c_uint64), ("parent_fd", c.c_int32)]


def apply_landlock():
    # No host workspace, procfs, home directory, signing material or write access.
    # The interpreter is started with -I -S. Add arithmetic packages explicitly,
    # without running user site hooks or accepting PYTHONPATH from the caller.
    libc = c.CDLL(None, use_errno=True)
    libc.syscall.argtypes = [c.c_long]  # syscall number, followed by variadic arguments
    libc.syscall.restype = c.c_long
    libc.prctl.argtypes = [c.c_int, c.c_ulong, c.c_ulong, c.c_ulong, c.c_ulong]
    libc.prctl.restype = c.c_int
    create, add, restrict = 444, 445, 446  # Linux landlock_* syscalls
    if libc.syscall(create, None, c.c_size_t(0), 1) < 3 or libc.prctl(38, 1, 0, 0, 0) != 0:  # NO_NEW_PRIVS
        raise RuntimeError("Landlock ABI 3 required")
    handled = c.c_uint64((1 << 15) - 1)  # all filesystem rights through TRUNCATE
    rules = libc.syscall(create, c.byref(handled), c.c_size_t(c.sizeof(handled)), 0)
    if rules < 0:
        raise OSError(c.get_errno())
    packages = site.getusersitepackages()
    sys.path.extend(["/usr/lib/python3/dist-packages", packages])
    read_dir = 1 << 3
    read = (1 << 2) | read_dir
    libraries = {"/usr/lib": read, "/usr/local/lib": read, packages: read_dir}
    libraries.update({os.path.join(packages, name): read for name in ("sympy", "mpmath", "z3")})
    for path, rights in libraries.items():
        if not os.path.isdir(path):
            continue
        fd = os.open(path, os.O_PATH | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            rule = PathBeneath(rights, fd)
            if libc.syscall(add, rules, 1, c.byref(rule), 0) != 0:
                raise OSError(c.get_errno())
        finally:
            os.close(fd)
    if libc.syscall(restrict, rules, 0) != 0:
        raise OSError(c.get_errno())
    os.close(rules)


def apply_seccomp():
    # Allow only local, single-process computation. In particular, no sockets,
    # ptrace, signaling the signer, fork, exec or leaving the runner's PGID.
    sec = c.CDLL("libseccomp.so.2")
    sec.seccomp_init.argtypes = [c.c_uint32]
    sec.seccomp_init.restype = c.c_void_p
    sec.seccomp_syscall_resolve_name.argtypes = [c.c_char_p]
    sec.seccomp_syscall_resolve_name.restype = c.c_int
    sec.seccomp_rule_add.argtypes = [c.c_void_p, c.c_uint32, c.c_int, c.c_uint]
    sec.seccomp_rule_add.restype = c.c_int
    sec.seccomp_load.argtypes = [c.c_void_p]
    sec.seccomp_load.restype = c.c_int
    sec.seccomp_release.argtypes = [c.c_void_p]
    sec.seccomp_release.restype = None
    filt = sec.seccomp_init(0x00050000 | errno.EPERM)
    if not filt:
        raise RuntimeError("seccomp unavailable")
    calls = """read readv pread64 write writev close fstat newfstatat statx lseek openat
        getdents64 readlink readlinkat access faccessat getcwd fcntl ioctl dup dup2
        mmap mprotect munmap mremap brk madvise futex getrandom getpid getppid gettid
        getuid geteuid getgid getegid uname sysinfo getrusage times
        clock_gettime clock_nanosleep nanosleep gettimeofday poll ppoll select pselect6
        rt_sigaction rt_sigprocmask rt_sigreturn sigaltstack sched_yield
        exit exit_group"""
    for name in calls.split():
        number = sec.seccomp_syscall_resolve_name(name.encode())
        if number >= 0 and sec.seccomp_rule_add(filt, 0x7FFF0000, number, 0) != 0:
            raise RuntimeError("seccomp rule failed")
    if sec.seccomp_load(filt) != 0:
        raise RuntimeError("seccomp load failed")
    sec.seccomp_release(filt)


resource.setrlimit(resource.RLIMIT_AS, (1 << 30, 1 << 30))
resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
source = sys.stdin.buffer.read()
sys.argv = sys.argv[1:]
apply_landlock()
apply_seccomp()
exec(compile(source, sys.argv[0], "exec"), {"__name__": "__main__", "__file__": sys.argv[0]})
