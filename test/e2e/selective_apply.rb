# rubocop:disable all

#
# This test verifies the `spc selective apply` CLI: it reads the selection from
# SEM_SELECTION by default, exits with 0 on success, and on an invalid
# selection exits with 1 and leaves the output file untouched.
#

require_relative "../e2e"
require 'yaml'

pipeline = %{
version: v1.0
name: Test
agent:
  machine:
    type: e1-standard-2

blocks:
  - name: Build
    run:
      when: "false"
    task:
      jobs:
        - name: Compile
          commands:
            - make build

  - name: Test
    run:
      when: "false"
    task:
      jobs:
        - name: Unit
          parallelism: 2
          commands:
            - make test FILES="$TEST_FILES"
        - name: Lint
          commands:
            - make lint

  - name: Deploy
    task:
      jobs:
        - name: Deploy
          commands:
            - make deploy

promotions:
  - name: Production
    pipeline_file: production.yml
}

input = "/tmp/selective-input.yml"
output = "/tmp/selective-output.yml"

File.write(input, pipeline)
File.delete(output) if File.exist?(output)

selection = '{"v":1,"targets":[{"block":"Test","job":"Unit","mode":"selected","tests":["test/a_test.rb","test/b_test.rb"],"env":"TEST_FILES"}]}'

ok = system({ "SEM_SELECTION" => selection }, "#{spc} selective apply --input #{input} --output #{output}")
assert_eq(ok, true)

assert_eq(YAML.load_file(output), YAML.load(%{
version: v1.0
name: Test [selective]
agent:
  machine:
    type: e1-standard-2

auto_cancel:
  running:
    when: "true"

blocks:
  - name: Build
    task:
      jobs:
        - name: Compile
          commands:
            - make build

  - name: Test
    task:
      jobs:
        - name: Unit
          env_vars:
            - name: TEST_FILES
              value: test/a_test.rb test/b_test.rb
          commands:
            - make test FILES="$TEST_FILES"

  - name: Deploy
    run:
      when: "false"
    task:
      jobs:
        - name: Deploy
          commands:
            - make deploy
}))

File.write(output, "untouched")

invalid = '{"v":1,"targets":[{"block":"Test","job":"Unit","mode":"selected","tests":["a; rm -rf /"],"env":"TEST_FILES"}]}'

ok = system("#{spc} selective apply --input #{input} --output #{output} --selection '#{invalid}'")
assert_eq(ok, false)
assert_eq($?.exitstatus, 1)
assert_eq(File.read(output), "untouched")

ok = system({ "SEM_SELECTION" => "" }, "#{spc} selective apply --input #{input} --output #{output}")
assert_eq(ok, false)
assert_eq($?.exitstatus, 1)
assert_eq(File.read(output), "untouched")
