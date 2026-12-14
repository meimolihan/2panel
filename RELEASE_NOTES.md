文件监控支持目录大小触发（阈值/变化量，周期统计自动执行脚本）+ 变化方向过滤（只涨/只跌/都触发）与稳定秒数延迟触发

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.3.3
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.3.3
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
