# Lista de contraseñas comunes

`common-passwords.txt` contiene las 10,000 contraseñas más comunes, una por línea. Konto la incluye en el
binario y rechaza cualquier contraseña nueva que esté en ella (sección 5.1 de la especificación).

- Origen: proyecto SecLists, archivo `Passwords/Common-Credentials/Pwdb_top-10000.txt`
  (<https://github.com/danielmiessler/SecLists>), descargado el 14 de diciembre de 2026.
- Licencia: MIT (la del proyecto SecLists).
- No es un dato de ningún usuario de Konto: es una lista pública que se usa solo para comparar.

Para actualizarla basta con reemplazar el archivo (texto UTF-8, una contraseña por línea) y volver a compilar.
