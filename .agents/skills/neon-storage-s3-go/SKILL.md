---
name: neon-storage-s3-go
description: >-
  Use this skill when configuring aws-sdk-go-v2/service/s3 for Neon Object
  Storage, implementing presigned PUT upload URLs, proxying image processing,
  or serving private user documents securely with presigned GET URLs and IDOR
  and XSS protections in the OneRoute Go backend.
---

# Neon Object Storage (S3-Compatible) + Go (`aws-sdk-go-v2`)

Sigue este patron para todo manejo de archivos en `backend/internal/shared/storage/` y en los modulos que almacenen imagenes o documentos de usuarios.

## 1. Separacion estricta de buckets y configuracion del cliente S3

- **Dos buckets obligatorios (nunca mezclar contenido):**
  - `S3_PUBLIC_BUCKET=public-media`: fotos de perfil, fotos de vehiculos y activos publicos.
  - `S3_PRIVATE_BUCKET=private-docs`: documentos personales sensibles (`DNI`, licencia, SOAT, tarjeta de propiedad, evidencias de incidentes/reportes/descargos, adjuntos de soporte/chat).
- **Configuracion de `github.com/aws/aws-sdk-go-v2/service/s3`** (implementada en `backend/internal/shared/storage/s3.go`):
  - Apuntar `o.BaseEndpoint` al endpoint S3 de la rama Neon (`S3_ENDPOINT`).
  - Activar **`o.UsePathStyle = true`** (obligatorio en Neon Object Storage; no soporta virtual-hosted-style).
  - Configurar `aws.RequestChecksumCalculationWhenRequired` y `aws.ResponseChecksumValidationWhenRequired` para que las URLs presigned PUT funcionen con clientes HTTP/Android estandar.
  - Usar credenciales estaticas desde variables de entorno (`S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY`) sin imprimirlas ni commitearlas jamas.

## 2. Patron de carga: Presigned PUT directo (por defecto)

Para evitar que el backend Go actue como cuello de botella de ancho de banda, usa `S3Storage.GeneratePresignedUploadURL(ctx, req)`:

1. **Validar entrada en servidor antes de firmar:**
   - Bucket destino explicito (`BucketTargetPublic` o `BucketTargetPrivate`).
   - Whitelist estricta de MIME (`image/jpeg`, `image/png`, `image/webp` en `public-media`; imagenes + `application/pdf` en `private-docs`). Rechazar HTML, SVG y ejecutables.
   - Tamano maximo estricto (`> 0`, max `5 MiB` en `public-media`, max `10 MiB` en `private-docs`).
   - TTL corto (`2m` a `5m`, maximo `15m`).
2. **Generar `object_key` UUID en el servidor:**
   - **NUNCA** confies en el nombre de archivo enviado por el cliente (previene colisiones y path traversal `../`).
   - Construye siempre `[prefijo_sanitizado/]<uuid>.<ext_derivada_del_MIME>`.
3. **Excepcion de carga via proxy en Go:**
   - Enruta el archivo a traves del backend Go (`UploadPublic` / `UploadPrivate`) **solo** cuando necesites inspeccionar magic bytes, eliminar metadatos EXIF o recomprimir/convertir imagenes a WebP antes de subirlas.

## 3. Patron de lectura segura para documentos privados (anti-IDOR y anti-XSS)

1. **En PostgreSQL guarda SOLO `object_key`:** nunca persistas URLs presigned en BD (expiran y filtran firmas).
2. **Autorizacion previa obligatoria (anti-IDOR):** antes de emitir una URL de descarga, valida JWT/sesion y verifica propiedad o rol autorizado (`document.usuario_id == auth_user_id` o `soporte`/`moderador`/`admin` autorizado).
3. **URL de descarga efimera con `Content-Disposition: attachment`:**
   - Usa `S3Storage.GeneratePresignedDownloadURL(ctx, objectKey, safeFilename, ttl)` apuntando **exclusivamente** al bucket privado (`private-docs`).
   - TTL estricto de **1 a 5 minutos** (defecto `3m`).
   - Fuerza siempre `ResponseContentDisposition = attachment` para impedir stored XSS (ejecucion inline de HTML/SVG en navegador).

## 4. Lectura de medios publicos y control de Egress (5 GB/mes)

- Construye URLs publicas mediante `S3Storage.BuildPublicURL(objectKey)` solo para objetos de `public-media`.
- Optimiza imagenes publicas (formatos ligeros como WebP, dimensiones razonables y cache HTTP/CDN en produccion) para no agotar la cuota compartida de **5 GB/mes de egress** del Free Tier de Neon.

## 5. Verificacion

```bash
cd backend
go test -v -race ./internal/shared/storage/...
go test -tags=neon_integration -v -count=1 -run "TestNeonDevObjectStorageBothBuckets" ./internal/shared/storage/...
```
