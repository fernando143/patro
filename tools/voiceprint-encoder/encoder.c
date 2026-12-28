#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "sherpa-onnx/c-api/c-api.h"

#ifndef VOICEPRINT_MODEL_ID
#define VOICEPRINT_MODEL_ID "wespeaker_en_voxceleb_CAM++"
#endif

static const char *model_id_from_env(void) {
  const char *id = getenv("VOICEPRINT_MODEL_ID");
  if (id && id[0] != '\0') {
    return id;
  }
  return VOICEPRINT_MODEL_ID;
}

int main(int argc, char **argv) {
  if (argc < 2) {
    fprintf(stderr, "usage: %s <wav-path> (VOICEPRINT_MODEL must point at the .onnx model)\n", argv[0]);
    return 2;
  }

  const char *model = getenv("VOICEPRINT_MODEL");
  if (!model || model[0] == '\0') {
    fprintf(stderr, "VOICEPRINT_MODEL is not set\n");
    return 1;
  }

  const SherpaOnnxWave *wave = SherpaOnnxReadWave(argv[1]);
  if (!wave) {
    fprintf(stderr, "cannot read %s\n", argv[1]);
    return 1;
  }

  SherpaOnnxSpeakerEmbeddingExtractorConfig config;
  memset(&config, 0, sizeof(config));
  config.model = model;
  config.num_threads = 1;
  config.debug = 0;
  config.provider = "cpu";

  const SherpaOnnxSpeakerEmbeddingExtractor *extractor =
      SherpaOnnxCreateSpeakerEmbeddingExtractor(&config);
  if (!extractor) {
    fprintf(stderr, "cannot load speaker embedding model %s\n", model);
    SherpaOnnxFreeWave(wave);
    return 1;
  }

  const SherpaOnnxOnlineStream *stream =
      SherpaOnnxSpeakerEmbeddingExtractorCreateStream(extractor);
  SherpaOnnxOnlineStreamAcceptWaveform(stream, wave->sample_rate, wave->samples,
                                       wave->num_samples);
  SherpaOnnxOnlineStreamInputFinished(stream);

  if (!SherpaOnnxSpeakerEmbeddingExtractorIsReady(extractor, stream)) {
    fprintf(stderr, "audio is too short for an embedding\n");
    SherpaOnnxDestroyOnlineStream(stream);
    SherpaOnnxDestroySpeakerEmbeddingExtractor(extractor);
    SherpaOnnxFreeWave(wave);
    return 1;
  }

  const float *vector = SherpaOnnxSpeakerEmbeddingExtractorComputeEmbedding(extractor, stream);
  int32_t dim = SherpaOnnxSpeakerEmbeddingExtractorDim(extractor);

  printf("{\"model\": \"%s\", \"vector\": [", model_id_from_env());
  for (int32_t i = 0; i < dim; i++) {
    if (i > 0) {
      printf(", ");
    }
    printf("%.9g", vector[i]);
  }
  printf("]}\n");

  SherpaOnnxSpeakerEmbeddingExtractorDestroyEmbedding(vector);
  SherpaOnnxDestroyOnlineStream(stream);
  SherpaOnnxDestroySpeakerEmbeddingExtractor(extractor);
  SherpaOnnxFreeWave(wave);
  return 0;
}
