// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

// Package gen holds the generators of the scanner kernels
// (../scan_float{32,64}_{vectorized,rounded}.go, ../relative_kernels.go).
// Each generator is a standalone program excluded from the build by
// "//go:build ignore"; run them all with:
//
//	go generate ./scanner/gen/
package gen

//go:generate go run ./gen_scan_float_vectorized.go
//go:generate go run ./gen_scan_float_rounded.go
//go:generate go run ./gen_relative.go
