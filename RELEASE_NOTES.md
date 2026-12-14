日志检索 ANSI 颜色码乱码修复 + tab 改名脚本仓库 + 任务列表与编辑弹窗显示任务 ID（便于填写依赖链）

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.3.2
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.3.2
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
