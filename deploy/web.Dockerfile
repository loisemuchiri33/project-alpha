FROM ghcr.io/cirruslabs/flutter:stable AS admin_builder
WORKDIR /src
COPY admin/zeni_admin ./admin/zeni_admin
ARG API_DOMAIN
RUN cd admin/zeni_admin \
    && flutter pub get \
    && flutter build web --release --dart-define=API_BASE=https://${API_DOMAIN}/api/v1

FROM caddy:2-alpine
COPY website /srv/site
COPY --from=admin_builder /src/admin/zeni_admin/build/web /srv/admin
COPY deploy/Caddyfile /etc/caddy/Caddyfile
