FROM nginxinc/nginx-unprivileged:1.27-alpine

COPY nginx-main.conf /etc/nginx/nginx.conf
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY security-headers.inc /etc/nginx/conf.d/security-headers.inc
COPY index.html styles.css app.js /usr/share/nginx/html/

EXPOSE 8080
