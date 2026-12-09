FROM nginxinc/nginx-unprivileged:1.27-alpine

COPY nginx-main.conf /etc/nginx/nginx.conf
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY security-headers.inc /etc/nginx/conf.d/security-headers.inc
COPY index.html styles.css app.js oneroute-logo.webp /usr/share/nginx/html/

USER root
RUN js_hash=$(sha256sum /usr/share/nginx/html/app.js | cut -c1-12) && \
    css_hash=$(sha256sum /usr/share/nginx/html/styles.css | cut -c1-12) && \
    logo_hash=$(sha256sum /usr/share/nginx/html/oneroute-logo.webp | cut -c1-12) && \
    sed -i "s|./styles.css|./styles.css?v=${css_hash}|g; s|./app.js|./app.js?v=${js_hash}|g; s|./oneroute-logo.webp|./oneroute-logo.webp?v=${logo_hash}|g" /usr/share/nginx/html/index.html && \
    chown -R 101:101 /usr/share/nginx/html
USER 101

EXPOSE 8080
