编辑监控弹窗增加状态/容量双模式开关（Pane 顶部开关行，两模式独立启停）；修复首次进入 UI 新手引导空白/无法加载（引导改登录后弹出、先填内容再显示、boot 容错与 splash 3s 兜底、sw.js 缓存升 v2 网络优先）

docker pull mobufan/2panel:latest

```bash
docker pull mobufan/2panel:v1.3.7
```

```bash
docker pull ghcr.io/meimolihan/2panel:latest
```

```bash
docker pull ghcr.io/meimolihan/2panel:v1.3.7
```

## 二进制安装
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/install.sh)" -p 8080 -d /var/lib/2panel
```

## 二进制卸载
```bash
bash -c "$(curl -sSL https://raw.githubusercontent.com/meimolihan/2Panel/main/scripts/uninstall.sh)" -y --purge
```
