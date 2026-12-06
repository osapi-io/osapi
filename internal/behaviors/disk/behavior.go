// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

// Package disk is the disk behavior: the usage of the host's local
// filesystems.
package disk

import (
	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/behavior"
)

// Behavior is the disk definition.
var Behavior = behavior.Register(behavior.Define(
	"disk", "Get the disk usage of target hosts",
	behavior.Node,
	behavior.API,
	behavior.Area(area.Hardware),
	behavior.CLI,
	// gohai reads /proc/mounts, df, lsblk and zfs on Linux, and mount and df
	// on macOS.
	behavior.Platform(behavior.PlatformLinux, newReader),
	behavior.Platform(behavior.PlatformDarwin, newReader),
	behavior.Runs("df"),
	behavior.RunsOnPlatform(behavior.PlatformLinux, "lsblk"),
	behavior.RunsOnPlatform(behavior.PlatformDarwin, "mount"),
	behavior.RunsIfPresent("zfs"),
	behavior.Read("get", Get).
		Describe("Get the disk usage of the host").
		Explain("Reads the size, the used space and the free space of each local "+
			"filesystem, in bytes: the mounts of /proc/mounts on Linux and of mount on "+
			"macOS, with their sizes from df. Local is ext2, ext3, ext4, xfs, btrfs, zfs, "+
			"f2fs and bcachefs on Linux, and apfs and hfs on macOS. Network and special "+
			"filesystems are left out. A device that is mounted at more than one path, "+
			"such as a btrfs filesystem with a subvolume at / and at /home, is one disk, "+
			"at its shortest path. A read in part, such as a btrfs allocation that the "+
			"agent cannot read, keeps the filesystems and gives the parts that failed "+
			"as warnings.").
		Example("A host with one local filesystem", GetInput{},
			Entry{
				Disks: []Disk{
					{Name: "/", Total: 52428800000, Used: 20971520000, Free: 31457280000},
				},
			},
			behavior.Exists("/proc/mounts", "/dev/sda1 / ext4 rw,relatime 0 0\ntmpfs /run tmpfs rw 0 0\n"),
			behavior.Prints("df -akP",
				"Filesystem 1024-blocks Used Available Capacity Mounted on\n"+
					"/dev/sda1 51200000 20480000 30720000 40% /\n"+
					"tmpfs 1024 0 1024 0% /run\n"),
			behavior.Prints("mount", "/dev/disk3s1 on / (apfs, local, journaled)\n"+
				"devfs on /dev (devfs, local, nobrowse)\n"),
			behavior.Prints("df -ki",
				"Filesystem 1024-blocks Used Available Capacity iused ifree %iused Mounted on\n"+
					"/dev/disk3s1 51200000 20480000 30720000 40% 100 200 1% /\n"),
		).
		Example("A btrfs filesystem with subvolumes at /home, / and /var", GetInput{},
			Entry{
				Disks: []Disk{
					{Name: "/", Total: 52428800000, Used: 20971520000, Free: 31457280000},
				},
			},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.Exists("/proc/mounts",
				"/dev/vda3 /home btrfs rw,relatime,subvol=/home 0 0\n"+
					"/dev/vda3 / btrfs rw,relatime,subvol=/root 0 0\n"+
					"/dev/vda3 /var btrfs rw,relatime,subvol=/var 0 0\n"),
			behavior.Prints("df -akP",
				"Filesystem 1024-blocks Used Available Capacity Mounted on\n"+
					"/dev/vda3 51200000 20480000 30720000 40% /home\n"+
					"/dev/vda3 51200000 20480000 30720000 40% /\n"+
					"/dev/vda3 51200000 20480000 30720000 40% /var\n"),
		).
		Example("A btrfs filesystem whose allocation the agent cannot read", GetInput{},
			Entry{
				Disks: []Disk{
					{Name: "/", Total: 52428800000, Used: 20971520000, Free: 31457280000},
				},
				Warnings: []string{"btrfs " + btrfsUUID + ": read " + btrfsTotal + ": read " +
					btrfsTotal + ": is a directory"},
			},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.Exists("/proc/mounts", "/dev/vda3 / btrfs rw,relatime,subvol=/root 0 0\n"),
			behavior.Prints("df -akP",
				"Filesystem 1024-blocks Used Available Capacity Mounted on\n"+
					"/dev/vda3 51200000 20480000 30720000 40% /\n"),
			behavior.Prints("lsblk -J -p -o NAME,UUID,LABEL,FSTYPE,MOUNTPOINT,PARTUUID,PARTLABEL",
				`{"blockdevices":[{"name":"/dev/vda3","uuid":"`+btrfsUUID+`",`+
					`"fstype":"btrfs","mountpoint":"/"}]}`),
			behavior.Exists(btrfsTotal+"/unreadable", ""),
			behavior.Exists("/sys/fs/btrfs/"+btrfsUUID+"/allocation/data/bytes_used", "0"),
		),
))

// btrfsUUID is the UUID of the examples' btrfs filesystem.
const btrfsUUID = "0b9e1c2a-1111-4222-8333-444455556666"

// btrfsTotal is the size file of the data allocation of the examples' btrfs
// filesystem.
const btrfsTotal = "/sys/fs/btrfs/" + btrfsUUID + "/allocation/data/total_bytes"
