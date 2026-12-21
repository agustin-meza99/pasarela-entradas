FROM nginxinc/nginx-unprivileged:alpine

USER root

RUN apk add --no-cache openssl \
    && mkdir -p /etc/nginx/certs \
    && chown -R 101:101 /etc/nginx/certs

COPY --chown=101:101 nginx/nginx.conf /etc/nginx/nginx.conf
COPY --chmod=755 nginx/entrypoint.sh /usr/local/bin/nginx-entrypoint.sh

USER 101

EXPOSE 8080 8443

ENTRYPOINT ["/usr/local/bin/nginx-entrypoint.sh"]
CMD ["nginx", "-g", "daemon off;"]
