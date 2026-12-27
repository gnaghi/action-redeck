#!/bin/sh
# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs Go tests that need hardware watchpoints in a throwaway virtual machine,
# for the systems that forbid them (kernel.perf_event_paranoid > 2).
# Nothing is installed and the disk of this computer is not visible inside.
#
#   scripts/test-vm.sh ./internal/daemon/server -test.run Cheat
#
# QEMU and KERNEL choose the programs, RACE=1 looks for data races and
# VM_TIMEOUT is in seconds (60). Needs busybox, setpriv, cpio and /dev/kvm.
set -eu

[ $# -ge 1 ] || { echo "usage: $0 package [test flags]" >&2; exit 2; }
pkg=$1
shift
qemu=${QEMU:-qemu-system-x86_64}
kernel=${KERNEL:-/boot/vmlinuz-$(uname -r)}
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
root=$dir/root

build_tests() {
	if [ -n "${RACE:-}" ]; then
		go test -race -c -o "$root/tests" "$pkg"
	else
		CGO_ENABLED=0 go test -c -o "$root/tests" "$pkg"
	fi
}

# Copies the shared libraries of the given programs; none when static.
copy_libraries() {
	ldd "$@" 2>/dev/null | grep -o '/[^ :]* (' | tr -d ' (' |
	while read -r lib; do
		mkdir -p "$root$(dirname "$lib")"
		cp -L "$lib" "$root$lib"
	done
}

write_init() {
	cat > "$root/init" <<'EOF'
#!/bin/busybox sh
b=/bin/busybox
$b mount -t proc p /proc
$b mount -t sysfs s /sys
$b mount -t tmpfs -o mode=1777 t /tmp
$b mount -t devtmpfs d /dev
$b ip link set lo up
$b ln -s busybox /bin/sh
echo 2 > /proc/sys/kernel/perf_event_paranoid
cd /tmp
HOME=/tmp TMPDIR=/tmp /bin/setpriv --reuid 1000 --regid 1000 --clear-groups /bin/sh /run
echo "exit status $?"
$b poweroff -f
EOF
	chmod +x "$root/init"
}

mkdir -p "$root/bin" "$root/etc" "$root/proc" "$root/sys" "$root/tmp" "$root/dev"
build_tests
cp "$(command -v busybox)" "$root/bin/busybox"
cp "$(command -v setpriv)" "$root/bin/setpriv"
copy_libraries "$root/bin/busybox" "$root/bin/setpriv" "$root/tests"
echo 'user:x:1000:1000::/tmp:/bin/sh' > "$root/etc/passwd"
echo "exec /tests -test.v $*" > "$root/run"
write_init
(cd "$root" && find . | cpio -o -H newc --quiet) > "$dir/initrd"

timeout "${VM_TIMEOUT:-60}" "$qemu" -enable-kvm -cpu host -smp 4 -m 1024 \
	-nodefaults -display none -no-reboot -serial stdio \
	-kernel "$kernel" -initrd "$dir/initrd" \
	-append "console=ttyS0 quiet panic=-1" | tee "$dir/log"
grep -q "^exit status 0" "$dir/log"
