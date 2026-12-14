版本更新检查改为加速镜像优先，修复国内网络有时检查不到更新的问题；新增 releases/latest 重定向检查路径，覆盖下载型镜像。

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.1
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.1
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
