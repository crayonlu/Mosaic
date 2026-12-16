const { withGradleProperties } = require('expo/config-plugins')

// R8 runs out of memory on release builds with the default 2 GB Gradle heap once the
// AI SDK and native markdown renderer are bundled. Pin a larger heap during prebuild.
const JVM_ARGS =
  '-Xmx6g -XX:MaxMetaspaceSize=1g -XX:+HeapDumpOnOutOfMemoryError -Dfile.encoding=UTF-8'

function withGradleJvmArgs(config) {
  return withGradleProperties(config, config => {
    const props = config.modResults.filter(
      item => !(item.type === 'property' && item.key === 'org.gradle.jvmargs')
    )
    props.push({ type: 'property', key: 'org.gradle.jvmargs', value: JVM_ARGS })
    config.modResults = props
    return config
  })
}

module.exports = withGradleJvmArgs
