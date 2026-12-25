前端视觉打磨 10 项：顶栏独立悬浮胶囊、亮色光球收敛、空状态光环、行操作主次分层、高级选项折叠条强化、Logo 渐变描边环、页脚单行化、扫描线降噪与暗色表头提亮

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.4.4
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.4.4
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
