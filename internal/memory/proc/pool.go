// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
// SPDX-License-Identifier: GPL-3.0-or-later

package proc

import (
	"sync"

	"golang.org/x/sys/unix"
)

// IOV_MAX is the most ranges the kernel accepts in one call.
const IOV_MAX = 1024

var regionReaderPool = sync.Pool{
	New: func() any {
		return &RegionReader{}
	},
}

func NewRegionReader(pid int, start, end uint64) *RegionReader {
	r := regionReaderPool.Get().(*RegionReader)
	r.pid = pid
	r.start = start
	r.end = end
	r.size = end - start
	r.off = 0
	return r
}

func freeRegionReader(r *RegionReader) {
	r.pid = 0
	regionReaderPool.Put(r)
}

var (
	localIovecPool = sync.Pool{
		New: func() any {
			s := make([]unix.Iovec, IOV_MAX)
			return &s
		},
	}
	remoteIovecPool = sync.Pool{
		New: func() any {
			s := make([]unix.RemoteIovec, IOV_MAX)
			return &s
		},
	}
)

func GetLocalIovec() *[]unix.Iovec {
	return localIovecPool.Get().(*[]unix.Iovec)
}

func GetRemoteIovec() *[]unix.RemoteIovec {
	return remoteIovecPool.Get().(*[]unix.RemoteIovec)
}

func FreeLocalIovec(localPtr *[]unix.Iovec) {
	localIovecPool.Put(localPtr)
}

func FreeRemoteIovec(remotePtr *[]unix.RemoteIovec) {
	remoteIovecPool.Put(remotePtr)
}

// FillIovecs makes local[i] the i-th value of buf and remote[i] the value of
// size bytes at addrs[i].
func FillIovecs(
	local []unix.Iovec,
	remote []unix.RemoteIovec,
	addrs []uint64,
	buf []byte,
	size int,
) {
	for i, addr := range addrs {
		local[i] = unix.Iovec{Base: &buf[i*size], Len: uint64(size)}
		remote[i] = unix.RemoteIovec{Base: uintptr(addr), Len: size}
	}
}
