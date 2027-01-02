set -eu
mkdir -p /guest/{dev,proc,sys,run} /guest/etc/systemd/system/multi-user.target.wants
touch /guest/etc/isolated-test
cp /work/{network,guest}.py /guest/root/
echo virtio_net >/guest/etc/modules-load.d/virtio.conf
cat >/guest/etc/systemd/system/verify.service <<'UNIT'
[Unit]
After=systemd-udev-settle.service systemd-sysctl.service lazgate-network.service
Wants=systemd-udev-settle.service
[Service]
Type=oneshot
ExecStart=/usr/bin/python3 -u /root/guest.py
ExecStopPost=/usr/bin/systemctl --no-block poweroff
StandardOutput=journal+console
StandardError=journal+console
UNIT
ln -s ../verify.service /guest/etc/systemd/system/multi-user.target.wants/
net=(-netdev user,id=isolated,restrict=on -device virtio-net-device,netdev=isolated)
if test -f /work/mq; then
 touch /guest/etc/test-mq
 net=(-netdev tap,id=isolated,queues=2,script=no,downscript=no,vhost=off -device virtio-net-device,mq=on,netdev=isolated)
fi
truncate -s 2400M /disk
mkfs.ext4 -q -d /guest /disk
for i in 1 2;do
 timeout 165 qemu-system-aarch64 -machine virt -cpu cortex-a72 -m 1024 -smp 2 -nographic -no-reboot -kernel /boot/vmlinuz-* -initrd /boot/initrd.img-* -append "console=ttyAMA0 root=/dev/vda rw net.ifnames=0 panic=2" -drive file=/disk,if=none,id=root,format=raw -device virtio-blk-device,drive=root "${net[@]}" -device virtio-rng-device
done
