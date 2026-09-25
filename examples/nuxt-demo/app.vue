<template>
  <div>
    <h1>nuxt-threeport-module demo — it's alive</h1>
    <p>Rendered at {{ renderedAt }}</p>
  </div>
</template>

<script setup lang="ts">
const renderedAt = new Date().toISOString()
</script>
