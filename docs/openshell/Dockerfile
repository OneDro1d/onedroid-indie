# Sandbox image for OneDroid Indie inside NVIDIA OpenShell (docs/INSTALL-OPENSHELL.md).
# Built from OpenShell's default workload image; adds Claude Code, git and the kit binary.
# Run on OpenShell 0.1.8 on 16 Nov 2026 with kit 737809d (laptop test), then with kit
# 7fd20c7, tmux and Claude Code 2.1.325 (the laptop install that stays).
FROM nvcr.io/nvidia/base/ubuntu:24.04

# tmux: to run Claude Code in a session that outlives `openshell sandbox exec` (INSTALL-OPENSHELL.md,
# step 8). It needs /dev/ptmx and /dev/pts read-write in policy.yaml.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git nodejs npm tmux \
 && rm -rf /var/lib/apt/lists/*

# Pinned: the network rule in policy.yaml names the binary's path, so check it again before you
# change this version (INSTALL-OPENSHELL.md, step 3). The unpinned line gave 2.1.322 on the first run
# and 2.1.325 later the same day.
RUN npm install -g @anthropic-ai/claude-code@2.1.325 \
 && npm cache clean --force

# The kit, built on the host with the doc's install line, cross-compiled for the sandbox
# (GOOS=linux, GOARCH of the sandbox). The build context holds this Dockerfile and that binary.
# --chmod: the build context may hold the binary as 0700 (a private temp dir), and the sandbox
# user (UID 1500) then gets "Permission denied", exit 126 (seen on 2026-11-16).
COPY --chmod=0755 onedroid /usr/local/bin/onedroid

# Non-root workload user; OpenShell refuses an image whose user is root.
RUN useradd -m -u 1500 -s /bin/bash sandbox
USER sandbox
WORKDIR /home/sandbox
