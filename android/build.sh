#!/bin/bash
# Build Ym_Bridge Android APK without Gradle.
# Needs: JDK 17, Android build-tools 34 + platform-34, Kotlin compiler.
# QR decoding uses ZXing core (Apache-2.0), fetched once from Maven Central
# into libs/ and verified by SHA-256; delete libs/ to re-fetch.
# Paths default to ~/workspace/tools (override with TB_TOOLS).
set -euo pipefail
APP="$(cd "$(dirname "$0")" && pwd)"
TOOLS="${TB_TOOLS:-$HOME/workspace/tools}"
JDK="$TOOLS/jdk-17"; BT="$TOOLS/build-tools/34.0.0"; AJ="$TOOLS/platform-34/android.jar"
KOTLINC="$TOOLS/kotlinc/bin/kotlinc"; STDLIB="$TOOLS/kotlinc/lib/kotlin-stdlib.jar"
OUT="${1:-$APP/build/textbridge.apk}"
ZXING="$APP/libs/core-3.5.3.jar"
ZXING_SHA256="8d8064c1636fdaef7189dd9055c7d59950a8940a12f2293956446ec3c109fd82"
if [ ! -f "$ZXING" ]; then
  mkdir -p "$APP/libs"
  curl -fsSL -o "$ZXING" https://repo1.maven.org/maven2/com/google/zxing/core/3.5.3/core-3.5.3.jar
fi
echo "$ZXING_SHA256  $ZXING" | sha256sum -c - >/dev/null || { echo "ZXing jar checksum mismatch"; exit 1; }
export JAVA_HOME="$JDK"; export PATH="$JDK/bin:$PATH"
cd "$APP"
rm -rf build && mkdir -p build/gen build/classes build/out
"$BT/aapt2" compile --dir res -o build/res.zip
"$BT/aapt2" link -o build/base.apk -I "$AJ" --manifest AndroidManifest.xml --java build/gen \
  --min-sdk-version 26 --target-sdk-version 34 --version-code 11 --version-name 2.4.1 build/res.zip
"$KOTLINC" -classpath "$AJ:$ZXING" -d build/classes $(find src -name "*.kt") $(find build/gen -name "*.java")
"$JDK/bin/javac" -classpath "$AJ" -d build/classes $(find build/gen -name "*.java")
"$BT/d8" --lib "$AJ" --min-api 26 --output build/out $(find build/classes -name "*.class") "$STDLIB" "$ZXING"
cp build/base.apk build/unsigned.apk
(cd build && zip -q -j unsigned.apk out/classes.dex)
"$BT/zipalign" -f -p 4 build/unsigned.apk build/aligned.apk
if [ ! -f textbridge.jks ]; then
  keytool -genkeypair -keystore textbridge.jks -alias tb -keyalg RSA -keysize 2048 \
    -validity 10000 -storepass textbridge -keypass textbridge \
    -dname "CN=TextBridge, O=Open Source, C=EG" >/dev/null 2>&1
fi
mkdir -p "$(dirname "$OUT")"
"$BT/apksigner" sign --ks textbridge.jks --ks-pass pass:textbridge --key-pass pass:textbridge \
  --min-sdk-version 26 --out "$OUT" build/aligned.apk
"$BT/apksigner" verify "$OUT" && echo "signature OK"
ls -la "$OUT"
