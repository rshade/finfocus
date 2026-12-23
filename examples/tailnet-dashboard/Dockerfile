ARG TAILSCALE_VERSION=1.106.4
ARG PULUMI_VERSION=3.282.0
FROM tailscale/tailscale:v${TAILSCALE_VERSION} AS tailscale

FROM pulumi/pulumi-base:${PULUMI_VERSION}
ARG FINFOCUS_VERSION=v0.5.17
ARG AWS_PUBLIC_VERSION=v0.3.5
ARG AWS_CE_VERSION=v0.1.7
ARG AWS_PRICE_REGION=us-east-1

COPY --from=tailscale /usr/local/bin/tailscale /usr/local/bin/tailscaled /usr/local/bin/containerboot /usr/local/bin/

RUN apt-get update && apt-get install -y --no-install-recommends jq tini && rm -rf /var/lib/apt/lists/* \
  && curl -fsSL https://finfocus.dev/install.sh \
    | FINFOCUS_VERSION=${FINFOCUS_VERSION} FINFOCUS_INSTALL_DIR=/usr/local/bin sh \
  && useradd --create-home --uid 1001 finfocus \
  && install -d -o finfocus -g finfocus /data /work

USER finfocus
ENV HOME=/home/finfocus
RUN finfocus plugin install aws-public@${AWS_PUBLIC_VERSION} --no-fallback --metadata="region=${AWS_PRICE_REGION}" \
  && finfocus plugin install aws-ce@${AWS_CE_VERSION} --no-fallback

# Large or worth keeping: Pulumi's provider plugins and the cost history.
RUN mkdir -p ~/.pulumi && ln -s /data/pulumi-plugins ~/.pulumi/plugins \
  && ln -s /data/history ~/.finfocus/history

COPY --chmod=0755 start.sh /usr/local/bin/start.sh
VOLUME /data
WORKDIR /work
# An unauthenticated request is refused with 401, which proves the server is up.
HEALTHCHECK --interval=30s --start-period=120s \
  CMD [ "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8765/)" = 401 ]
ENTRYPOINT ["tini", "--", "bash", "/usr/local/bin/start.sh"]
