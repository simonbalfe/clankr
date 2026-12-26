FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    git \
    tmux \
    && curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg | dd of=/usr/share/keyrings/githubcli-archive-keyring.gpg \
    && chmod go+r /usr/share/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" > /etc/apt/sources.list.d/github-cli.list \
    && apt-get update && apt-get install -y --no-install-recommends gh \
    && rm -rf /var/lib/apt/lists/*

RUN WORKERD_TGZ=$(curl -fsSL https://registry.npmjs.org/@cloudflare/workerd-linux-64/latest | sed -n 's/.*"tarball":"\([^"]*\)".*/\1/p') \
    && mkdir -p /tmp/wk \
    && curl -fsSL "$WORKERD_TGZ" | tar -xz -C /tmp/wk \
    && mv /tmp/wk/package/bin/workerd /usr/local/bin/workerd \
    && chmod +x /usr/local/bin/workerd \
    && rm -rf /tmp/wk \
    && curl -fsSL https://sbx.stannaz.uk/install.sh | sh \
    && if [ -f /root/.local/bin/sbx ]; then mv /root/.local/bin/sbx /usr/local/bin/sbx; fi

WORKDIR /app
COPY clankr-linux-amd64 /usr/local/bin/clankr
COPY web/dist /app/web/dist

ENV HOST=0.0.0.0
ENV PORT=8787
ENV WEBHOOK_PORT=8789
ENV CLANKR_WEB_DIR=/app/web/dist
ENV WORKERD_BIN=/usr/local/bin/workerd

EXPOSE 8787 8789
CMD ["/usr/local/bin/clankr"]
