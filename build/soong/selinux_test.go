// Copyright 2024 The Android Open Source Project
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package selinux

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"android/soong/android"
)

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

var prepareForTest = android.GroupFixturePreparers(
	android.FixtureModifyProductVariables(func(variables android.FixtureProductVariables) {
		buildFlags := make(map[string]string)
		buildFlags["RELEASE_FLAGS_BAR"] = "true"
		buildFlags["RELEASE_FLAGS_FOO1"] = "false"
		// "RELEASE_FLAGS_FOO2" is missing
		buildFlags["RELEASE_AVF_ENABLE_DEVICE_ASSIGNMENT"] = "true"
		variables.BuildFlags = buildFlags
	}),
	android.FixtureRegisterWithContext(func(ctx android.RegistrationContext) {
		ctx.RegisterModuleType("se_flags", flagsFactory)
		ctx.RegisterModuleType("se_flags_collector", flagsCollectorFactory)
		ctx.RegisterModuleType("se_policy_conf", policyConfFactory)
		ctx.RegisterModuleType("se_policy_cil", policyCilFactory)
	}),
	android.PrepareForTestWithHostTools("checkpolicy", "build_sepolicy", "secilc", "rename_base_typeattr"),
)

func TestFlagCollector(t *testing.T) {
	t.Parallel()

	ctx := android.GroupFixturePreparers(
		prepareForTest,
		android.FixtureAddTextFile("package_bar/Android.bp", `
			se_flags {
				name: "se_flags_bar",
				flags: ["RELEASE_FLAGS_BAR"],
				export_to: ["se_flags_collector"],
			}
			`),
		android.FixtureAddTextFile("package_foo/Android.bp", `
			se_flags {
				name: "se_flags_foo",
				flags: ["RELEASE_FLAGS_FOO1", "RELEASE_FLAGS_FOO2"],
				export_to: ["se_flags_collector"],
			}
			`),
		android.FixtureAddTextFile("system/sepolicy/Android.bp", `
			se_flags {
				name: "se_flags",
				flags: ["RELEASE_AVF_ENABLE_DEVICE_ASSIGNMENT"],
				export_to: ["se_flags_collector"],
			}
			se_flags_collector {
				name: "se_flags_collector",
			}
			`),
	).RunTest(t).TestContext

	collectorModule := ctx.ModuleForTests(t, "se_flags_collector", "").Module()
	collectorData, ok := android.OtherModuleProvider(ctx.OtherModuleProviderAdaptor(), collectorModule, buildFlagsInfoProvider)
	if !ok {
		t.Errorf("se_flags_collector must provide buildFlags")
		return
	}

	actual := flagsToM4Macros(collectorData.BuildFlags)
	expected := []string{
		"-D target_flag_RELEASE_AVF_ENABLE_DEVICE_ASSIGNMENT=true",
		"-D target_flag_RELEASE_FLAGS_BAR=true",
		"-D target_flag_RELEASE_FLAGS_FOO1=false",
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("M4 macros were not exported correctly"+
			"\nactual:   %v"+
			"\nexpected: %v",
			actual,
			expected,
		)
	}
}

func TestPolicyCilWithSrcs(t *testing.T) {
	t.Parallel()

	ctx := android.GroupFixturePreparers(
		prepareForTest,
		android.FixtureAddTextFile("system/sepolicy/Android.bp", `
			se_policy_cil {
				name: "my_policy.cil",
				srcs: [
					"a.te",
					"b.te",
				],
				installable: false,
			}
		`),
		android.FixtureAddTextFile("system/sepolicy/a.te", "type a;"),
		android.FixtureAddTextFile("system/sepolicy/b.te", "type b;"),
	).RunTest(t).TestContext

	myCil := ctx.ModuleForTests(t, "my_policy.cil", "")

	// Check if intermediate conf is generated first
	confPath := myCil.MaybeOutput("my_policy.cil.conf")
	if confPath.Rule == nil {
		t.Fatalf("Expected my_policy.cil.conf to be generated")
	}

	// Check if checkpolicy compiles this conf to cil
	cilPath := myCil.Output("my_policy.cil")
	foundConfInput := false
	for _, input := range append(cilPath.Inputs, cilPath.Implicits...) {
		if input.String() == confPath.Output.String() {
			foundConfInput = true
			break
		}
	}
	if !foundConfInput {
		t.Errorf("Expected my_policy.cil.conf to be an input of my_policy.cil, inputs: %v, implicits: %v", cilPath.Inputs, cilPath.Implicits)
	}
}

func TestPolicyCilUnbundled(t *testing.T) {
	t.Parallel()

	ctx := android.GroupFixturePreparers(
		prepareForTest,
		android.FixtureAddTextFile("system/sepolicy/Android.bp", `
			se_policy_cil {
				name: "base_policy.cil",
				srcs: ["base.te"],
				installable: false,
			}
			se_policy_cil {
				name: "my_policy.cil",
				srcs: ["my.te"],
				rename_typeattr: {
					prefix: "my_prefix",
					base_cils: [":base_policy.cil"],
				},
				installable: false,
			}
		`),
		android.FixtureAddTextFile("system/sepolicy/base.te", "type base;"),
		android.FixtureAddTextFile("system/sepolicy/my.te", "type my;"),
	).RunTest(t).TestContext

	myCil := ctx.ModuleForTests(t, "my_policy.cil", "")

	// Check if checkpolicy compiles this conf to unprocessed CIL
	unprocessedPath := myCil.Output("my_policy.cil.unprocessed")
	if unprocessedPath.Rule == nil {
		t.Errorf("Expected my_policy.cil.unprocessed to be generated")
	}

	// Check if rename_base_typeattr runs and takes unprocessed as input
	cilPath := myCil.Output("my_policy.cil")

	// Verify that base_policy.cil is registered as a dependency
	foundBaseDep := false
	for _, input := range cilPath.Implicits {
		if strings.Contains(input.String(), "base_policy.cil") {
			foundBaseDep = true
			break
		}
	}
	if !foundBaseDep {
		t.Errorf("Expected base_policy.cil to be an implicit dependency of my_policy.cil, implicits: %v", cilPath.Implicits)
	}
}
