# Dense inference

The default build uses a flat forest for the exact Local and Clock checkpoints pinned in dense.go. Other model files use leaves. Set PRIZRAK_SMART_BACKEND=leaves before starting the process to force the original backend. The optional smart_dense_aot build tag compiles the same numeric splits into Go. In this build PRIZRAK_SMART_BACKEND=flat selects the array implementation. No YAML migration is needed. The model file is still required.

Only the two verified SHA-256 digests are eligible. Do not extend the allowlist without checking transforms, split types, missing values, unused features, bounds and parity. Regenerate dense_generated.go with tools/smart-model/v13/dense_generate.py from Prizrak-SMART and gofmt. Generated code adds both model definitions to the tagged executable. A model change needs a matching generator change and a rebuild to enable AOT. The verified model and transform data are read from a single snapshot. Reload publishes a replacement under the existing mutex. Prediction uses a private stack buffer for each call.

Dense omits unused slots 19–21 and 26–31 while retaining the domain classification used for slot 25. Matching service keywords are indexed by their first two bytes and resolved in the same global priority order. Unicode, numeric and special hosts use the reference classifier. Cold inputs below DefaultMinSampleCount still bypass prediction.

For testing set SMART_FIXTURES to the directory containing local.bin, clock.bin and volume.bin. Set SMART_LONG to the output of dense_vectors.py for extended parity. Run go test ./component/smart/... with and without -tags smart_dense_aot. Use -race on a supported host. The benchmark results apply only to the configurations described in the SMART integration report.
